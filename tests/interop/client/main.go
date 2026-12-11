// Interop test of the tigr-http server (tests/net_srv.tg) with the Go net/http client as the
// oracle: keep-alive, pipelining, streaming of 100 MB bodies in both directions, ranges and
// conditional requests, multipart, limits, graceful shutdown.
//
//	go run . -server <net_srv binary> -dir <work dir> [-big 100000000] [-port 18400]
package main

import (
	"bufio"
	"bytes"
	"context"
	"compress/gzip"
	"crypto/sha256"
	"flag"
	"fmt"
	"hash/adler32"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var (
	serverExe = flag.String("server", "", "path of the net_srv binary")
	workDir   = flag.String("dir", "", "work directory (created)")
	bigSize   = flag.Int64("big", 100000000, "size of the large transfers in bytes")
	cliExe    = flag.String("client", "", "path of the net_cli binary (the Tigr client, tested against a Go server)")
	basePort  = flag.Int("port", 18400, "first port to use")
	only      = flag.String("only", "", "run only the tests whose name contains this")
)

var failures, checks int

func check(name string, ok bool, format string, args ...any) {
	checks++
	if ok {
		fmt.Printf("ok    %s\n", name)
		return
	}
	failures++
	fmt.Printf("FAIL  %s: %s\n", name, fmt.Sprintf(format, args...))
}

func want(name string) bool { return *only == "" || strings.Contains(name, *only) }

// patReader yields the bytes (off+i) % 251 for n bytes.
type patReader struct{ off, n int64 }

func (p *patReader) Read(b []byte) (int, error) {
	if p.n <= 0 {
		return 0, io.EOF
	}
	if int64(len(b)) > p.n {
		b = b[:p.n]
	}
	for i := range b {
		b[i] = byte((p.off + int64(i)) % 251)
	}
	p.off += int64(len(b))
	p.n -= int64(len(b))
	return len(b), nil
}

func patBytes(off, n int64) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte((off + int64(i)) % 251)
	}
	return b
}

func patAdler(n int64) uint32 {
	h := adler32.New()
	io.Copy(h, &patReader{0, n})
	return h.Sum32()
}

type server struct {
	cmd  *exec.Cmd
	port int
	base string
	xor  bool
}

func startServer(root, scratch string, port int, extra ...string) *server {
	args := []string{fmt.Sprintf("port=%d", port), "root=" + root, "scratch=" + scratch}
	args = append(args, extra...)
	cmd := exec.Command(*serverExe, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		fmt.Println("cannot start server:", err)
		os.Exit(2)
	}
	s := &server{cmd: cmd, port: port, base: fmt.Sprintf("http://127.0.0.1:%d", port)}
	for i := 0; i < 100; i++ {
		c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 200*time.Millisecond)
		if err == nil {
			c.Close()
			return s
		}
		time.Sleep(50 * time.Millisecond)
	}
	fmt.Println("server did not start")
	cmd.Process.Kill()
	os.Exit(2)
	return nil
}

func (s *server) stop() {
	done := make(chan struct{})
	go func() { s.cmd.Wait(); close(done) }()
	c := &http.Client{Timeout: 3 * time.Second}
	if s.xor {
		c.Transport = &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			cc, err := (&net.Dialer{}).DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			return xorConn{cc}, nil
		}}
	}
	if r, err := c.Get(s.base + "/quit"); err == nil {
		io.Copy(io.Discard, r.Body)
		r.Body.Close()
	}
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		s.cmd.Process.Kill()
		<-done
		fmt.Println("note: server killed after /quit timeout")
	}
}

func setup(dir string) (root, scratch string) {
	root = filepath.Join(dir, "www")
	scratch = filepath.Join(dir, "scratch")
	os.MkdirAll(filepath.Join(root, "sub"), 0o755)
	os.MkdirAll(scratch, 0o755)
	os.WriteFile(filepath.Join(root, "hello.txt"), []byte("hello world\n"), 0o644)
	os.WriteFile(filepath.Join(root, "empty.txt"), nil, 0o644)
	os.WriteFile(filepath.Join(root, "pattern.bin"), patBytes(0, 3000000), 0o644)
	os.WriteFile(filepath.Join(root, "sub", "index.html"), []byte("<h1>index of sub</h1>"), 0o644)
	os.WriteFile(filepath.Join(root, "with space.txt"), []byte("spaces\n"), 0o644)
	os.WriteFile(filepath.Join(root, "café.txt"), []byte("accent\n"), 0o644)
	page := []byte(strings.Repeat("<p>compressible page</p>\n", 200))
	os.WriteFile(filepath.Join(root, "page.html"), page, 0o644)
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	w.Write(page)
	w.Close()
	os.WriteFile(filepath.Join(root, "page.html.gz"), gz.Bytes(), 0o644)
	os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("SECRET\n"), 0o644)
	return
}

func newClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{DisableCompression: true, ExpectContinueTimeout: 2 * time.Second, MaxIdleConnsPerHost: 4},
		Timeout:   120 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func readAll(r *http.Response) []byte {
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	return b
}

func do(c *http.Client, method, url string, hdr map[string]string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		return nil, err
	}
	if l, ok := body.(interface{ Len() int }); ok && l.Len() > 0 {
		req.ContentLength = int64(l.Len())
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	return c.Do(req)
}

func rawExchange(addr string, send string, readFor time.Duration) string {
	c, err := net.Dial("tcp", addr)
	if err != nil {
		return "DIAL ERROR " + err.Error()
	}
	defer c.Close()
	c.Write([]byte(send))
	c.SetReadDeadline(time.Now().Add(readFor))
	b, _ := io.ReadAll(c)
	return string(b)
}

func main() {
	flag.Parse()
	if *serverExe == "" || *workDir == "" {
		fmt.Println("usage: -server <binary> -dir <dir>")
		os.Exit(2)
	}
	os.RemoveAll(*workDir)
	os.MkdirAll(*workDir, 0o755)
	root, scratch := setup(*workDir)

	a := startServer(root, scratch, *basePort, "stream=65536", "max_body=1048576")
	client := newClient()
	testBasics(a, client)
	testStatic(a, client)
	testMultipart(a, client)
	testLarge(a, client, scratch)
	a.stop()

	b := startServer(root, scratch, *basePort+1, "head_timeout=700", "idle_timeout=700", "body_timeout=700", "max_stream=1000000", "max_conn=4", "max_reqs=3", "max_head=8192")
	testLimits(b, client)
	b.stop()

	lx := startServer(root, scratch, *basePort+3, "stream=65536", "layer_xor=1")
	lx.xor = true
	testLayered(lx)
	lx.stop()

	cs := startServer(root, scratch, *basePort+2, "stream=65536")
	testShutdown(cs)

	testTigrClient()

	fmt.Printf("\n%d checks, %d failures\n", checks, failures)
	if failures > 0 {
		os.Exit(1)
	}
}

func testBasics(s *server, c *http.Client) {
	if !want("basics") {
		return
	}
	r, err := c.Get(s.base + "/hello/tigr")
	if err != nil {
		check("basics/hello", false, "%v", err)
		return
	}
	b := readAll(r)
	check("basics/hello", r.StatusCode == 200 && string(b) == "hello tigr\n" && r.Header.Get("Content-Length") == "11", "status %d body %q", r.StatusCode, b)

	// keep-alive: the second request reuses the connection
	reused := false
	trace := &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) { reused = i.Reused }}
	req, _ := http.NewRequest("GET", s.base+"/hello/again", nil)
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
	r, err = c.Do(req)
	if err == nil {
		readAll(r)
	}
	check("basics/keep-alive", err == nil && reused, "reused=%v err=%v", reused, err)

	// pipelining: three requests in one write, answers in order
	resp := rawExchange(fmt.Sprintf("127.0.0.1:%d", s.port), "GET /hello/a HTTP/1.1\r\nHost: x\r\n\r\nGET /hello/b HTTP/1.1\r\nHost: x\r\n\r\nGET /hello/c HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n", 3*time.Second)
	ia, ib, ic := strings.Index(resp, "hello a"), strings.Index(resp, "hello b"), strings.Index(resp, "hello c")
	check("basics/pipelining", ia > 0 && ib > ia && ic > ib && strings.Count(resp, "HTTP/1.1 200") == 3, "%q", resp)

	// echo
	for _, n := range []int{0, 1, 1000, 60000} {
		body := patBytes(0, int64(n))
		r, err = do(c, "POST", s.base+"/echo", map[string]string{"Content-Type": "application/octet-stream"}, bytes.NewReader(body))
		if err != nil {
			check(fmt.Sprintf("basics/echo %d", n), false, "%v", err)
			continue
		}
		got := readAll(r)
		check(fmt.Sprintf("basics/echo %d", n), r.StatusCode == 200 && bytes.Equal(got, body), "status %d len %d", r.StatusCode, len(got))
	}

	// errors and methods
	r, _ = c.Get(s.base + "/nosuch")
	b = readAll(r)
	check("basics/404", r.StatusCode == 404, "status %d", r.StatusCode)
	r, _ = do(c, "DELETE", s.base+"/hello/x", nil, nil)
	readAll(r)
	check("basics/405 allow", r.StatusCode == 405 && strings.Contains(r.Header.Get("Allow"), "GET"), "status %d allow %q", r.StatusCode, r.Header.Get("Allow"))
	r, _ = do(c, "HEAD", s.base+"/hello/x", nil, nil)
	b = readAll(r)
	check("basics/head", r.StatusCode == 200 && len(b) == 0 && r.Header.Get("Content-Length") == "8", "status %d len %d cl %q", r.StatusCode, len(b), r.Header.Get("Content-Length"))
	r, _ = c.Get(s.base + "/nobody")
	b = readAll(r)
	check("basics/204", r.StatusCode == 204 && len(b) == 0 && r.Header.Get("Content-Length") == "", "status %d cl %q", r.StatusCode, r.Header.Get("Content-Length"))
	r, _ = c.Get(s.base + "/headers")
	b = readAll(r)
	check("basics/headers seen", strings.Contains(string(b), "User-Agent: Go-http-client"), "%q", b)

	// request smuggling shapes are refused
	addr := fmt.Sprintf("127.0.0.1:%d", s.port)
	resp = rawExchange(addr, "POST /echo HTTP/1.1\r\nHost: x\r\nContent-Length: 4\r\nTransfer-Encoding: chunked\r\n\r\n0\r\n\r\n", 2*time.Second)
	check("basics/CL+TE refused", strings.HasPrefix(resp, "HTTP/1.1 400"), "%q", resp)
	resp = rawExchange(addr, "GET /hello/x HTTP/1.1\r\nHost: x\r\nX-A : b\r\n\r\n", 2*time.Second)
	check("basics/space before colon refused", strings.HasPrefix(resp, "HTTP/1.1 400"), "%q", resp)
	resp = rawExchange(addr, "GET /hello/x HTTP/1.0\r\n\r\n", 2*time.Second)
	check("basics/http10 closes", strings.HasPrefix(resp, "HTTP/1.1 200") && strings.Contains(resp, "hello x") && strings.Contains(resp, "Connection: close"), "%q", resp)
	resp = rawExchange(addr, "GET /hello/x HTTP/2.5\r\n\r\n", 2*time.Second)
	check("basics/bad version", strings.HasPrefix(resp, "HTTP/1.1 505"), "%q", resp)
	// chunked small body with a trailer is accepted by the streaming upload route
	resp = rawExchange(addr, "PUT /upload/t HTTP/1.1\r\nHost: x\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n5\r\nhello\r\n6;ext=1\r\n world\r\n0\r\nX-T: 1\r\n\r\n", 3*time.Second)
	check("basics/chunked upload", strings.Contains(resp, "\"bytes\":11"), "%q", resp)
}

func testStatic(s *server, c *http.Client) {
	if !want("static") {
		return
	}
	get := func(path string, hdr map[string]string) (*http.Response, []byte) {
		r, err := do(c, "GET", s.base+path, hdr, nil)
		if err != nil {
			return &http.Response{StatusCode: -1}, nil
		}
		return r, readAll(r)
	}
	r, b := get("/static/hello.txt", nil)
	etag := r.Header.Get("ETag")
	lm := r.Header.Get("Last-Modified")
	check("static/whole", r.StatusCode == 200 && string(b) == "hello world\n" && etag != "" && lm != "" && r.Header.Get("Accept-Ranges") == "bytes" && strings.HasPrefix(r.Header.Get("Content-Type"), "text/plain"), "status %d %q etag %q", r.StatusCode, b, etag)
	_, perr := http.ParseTime(lm)
	check("static/last-modified parses", perr == nil, "%v", perr)

	r, b = get("/static/pattern.bin", map[string]string{"Range": "bytes=1000-1999"})
	check("static/range", r.StatusCode == 206 && bytes.Equal(b, patBytes(1000, 1000)) && r.Header.Get("Content-Range") == "bytes 1000-1999/3000000", "status %d cr %q len %d", r.StatusCode, r.Header.Get("Content-Range"), len(b))
	r, b = get("/static/pattern.bin", map[string]string{"Range": "bytes=-500"})
	check("static/suffix range", r.StatusCode == 206 && bytes.Equal(b, patBytes(2999500, 500)) && r.Header.Get("Content-Range") == "bytes 2999500-2999999/3000000", "status %d cr %q", r.StatusCode, r.Header.Get("Content-Range"))
	r, b = get("/static/pattern.bin", map[string]string{"Range": "bytes=2999990-"})
	check("static/open range", r.StatusCode == 206 && len(b) == 10, "status %d len %d", r.StatusCode, len(b))
	r, b = get("/static/pattern.bin", map[string]string{"Range": "bytes=5000000-"})
	check("static/unsatisfiable", r.StatusCode == 416 && r.Header.Get("Content-Range") == "bytes */3000000", "status %d cr %q", r.StatusCode, r.Header.Get("Content-Range"))
	r, b = get("/static/pattern.bin", map[string]string{"Range": "bytes=abc"})
	check("static/malformed range", r.StatusCode == 416, "status %d", r.StatusCode)

	r, b = get("/static/pattern.bin", map[string]string{"Range": "bytes=0-9,100-109,2000000-2000009"})
	mt, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	okm := r.StatusCode == 206 && mt == "multipart/byteranges"
	if okm {
		mr := multipart.NewReader(bytes.NewReader(b), params["boundary"])
		offs := []int64{0, 100, 2000000}
		for i := 0; i < 3; i++ {
			p, err := mr.NextPart()
			if err != nil {
				okm = false
				break
			}
			data, _ := io.ReadAll(p)
			okm = okm && bytes.Equal(data, patBytes(offs[i], 10)) && strings.HasPrefix(p.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-%d/3000000", offs[i], offs[i]+9))
		}
	}
	check("static/multipart byteranges", okm, "status %d type %q len %d cl %q", r.StatusCode, r.Header.Get("Content-Type"), len(b), r.Header.Get("Content-Length"))
	check("static/multipart length", r.Header.Get("Content-Length") == strconv.Itoa(len(b)), "cl %q len %d", r.Header.Get("Content-Length"), len(b))

	r, b = get("/static/hello.txt", map[string]string{"If-None-Match": etag})
	check("static/304 etag", r.StatusCode == 304 && len(b) == 0, "status %d", r.StatusCode)
	r, b = get("/static/hello.txt", map[string]string{"If-None-Match": `"other"`})
	check("static/200 other etag", r.StatusCode == 200, "status %d", r.StatusCode)
	r, b = get("/static/hello.txt", map[string]string{"If-Modified-Since": lm})
	check("static/304 since", r.StatusCode == 304, "status %d", r.StatusCode)
	r, b = get("/static/hello.txt", map[string]string{"If-Match": `"zzz"`})
	check("static/412 if-match", r.StatusCode == 412, "status %d", r.StatusCode)
	rp, _ := do(c, "HEAD", s.base+"/static/pattern.bin", nil, nil)
	readAll(rp)
	petag := rp.Header.Get("ETag")
	r, b = get("/static/pattern.bin", map[string]string{"Range": "bytes=0-9", "If-Range": petag})
	check("static/if-range match", r.StatusCode == 206 && len(b) == 10, "status %d len %d", r.StatusCode, len(b))
	r, b = get("/static/pattern.bin", map[string]string{"Range": "bytes=0-9", "If-Range": `"stale"`})
	check("static/if-range stale", r.StatusCode == 200 && len(b) == 3000000, "status %d len %d", r.StatusCode, len(b))
	r, _ = do(c, "HEAD", s.base+"/static/pattern.bin", nil, nil)
	hb := readAll(r)
	check("static/head", r.StatusCode == 200 && len(hb) == 0 && r.Header.Get("Content-Length") == "3000000", "status %d cl %q", r.StatusCode, r.Header.Get("Content-Length"))

	r, b = get("/static/page.html", map[string]string{"Accept-Encoding": "gzip"})
	zr, zerr := gzip.NewReader(bytes.NewReader(b))
	var unz []byte
	if zerr == nil {
		unz, _ = io.ReadAll(zr)
	}
	check("static/precompressed gzip", r.StatusCode == 200 && r.Header.Get("Content-Encoding") == "gzip" && strings.Contains(r.Header.Get("Vary"), "Accept-Encoding") && strings.Contains(string(unz), "compressible page") && strings.HasPrefix(r.Header.Get("Content-Type"), "text/html"), "status %d ce %q ct %q err %v", r.StatusCode, r.Header.Get("Content-Encoding"), r.Header.Get("Content-Type"), zerr)
	r, b = get("/static/page.html", map[string]string{"Accept-Encoding": "identity"})
	check("static/no gzip without accept", r.StatusCode == 200 && r.Header.Get("Content-Encoding") == "" && strings.Contains(string(b), "compressible page"), "status %d ce %q", r.StatusCode, r.Header.Get("Content-Encoding"))

	r, b = get("/static/empty.txt", nil)
	check("static/empty file", r.StatusCode == 200 && len(b) == 0 && r.Header.Get("Content-Length") == "0", "status %d cl %q", r.StatusCode, r.Header.Get("Content-Length"))
	r, b = get("/static/sub", nil)
	check("static/directory index", r.StatusCode == 200 && strings.Contains(string(b), "index of sub"), "status %d %q", r.StatusCode, b)
	r, b = get("/static/with%20space.txt", nil)
	check("static/space in name", r.StatusCode == 200 && string(b) == "spaces\n", "status %d %q", r.StatusCode, b)
	r, b = get("/static/caf%C3%A9.txt", nil)
	check("static/unicode name", r.StatusCode == 200 && string(b) == "accent\n", "status %d %q", r.StatusCode, b)
	r, b = get("/static/missing.txt", nil)
	check("static/404", r.StatusCode == 404, "status %d", r.StatusCode)

	// path traversal in raw form: the server must never leave the root
	addr := fmt.Sprintf("127.0.0.1:%d", s.port)
	for _, p := range []string{"/static/../secret.txt", "/static/%2e%2e/secret.txt", "/static/..%2fsecret.txt", "/static/sub/../../secret.txt", "/static/sub/..%5c..%5csecret.txt", "/static/%00", "/static/%zz"} {
		resp := rawExchange(addr, "GET "+p+" HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n", 2*time.Second)
		check("static/traversal "+p, !strings.Contains(resp, "SECRET") && (strings.HasPrefix(resp, "HTTP/1.1 404") || strings.HasPrefix(resp, "HTTP/1.1 400")), "%q", resp)
	}
}

func testMultipart(s *server, c *http.Client) {
	if !want("multipart") {
		return
	}
	type part struct {
		name, file string
		size       int64
	}
	build := func(parts []part, boundary string) (io.Reader, string, int64) {
		pr, pw := io.Pipe()
		mw := multipart.NewWriter(pw)
		if boundary != "" {
			mw.SetBoundary(boundary)
		}
		go func() {
			for _, p := range parts {
				var w io.Writer
				var err error
				if p.file != "" {
					w, err = mw.CreateFormFile(p.name, p.file)
				} else {
					w, err = mw.CreateFormField(p.name)
				}
				if err != nil {
					pw.CloseWithError(err)
					return
				}
				io.Copy(w, &patReader{0, p.size})
			}
			mw.Close()
			pw.Close()
		}()
		return pr, mw.FormDataContentType(), 0
	}
	run := func(name string, parts []part, boundary string) {
		body, ct, _ := build(parts, boundary)
		r, err := do(c, "POST", s.base+"/form", map[string]string{"Content-Type": ct}, body)
		if err != nil {
			check(name, false, "%v", err)
			return
		}
		out := string(readAll(r))
		ok := r.StatusCode == 200
		for _, p := range parts {
			want := fmt.Sprintf(`{"name":%q,"filename":%q,"size":%d,"adler":%d}`, p.name, p.file, p.size, patAdler(p.size))
			ok = ok && strings.Contains(out, want)
		}
		check(name, ok, "status %d out %.400s", r.StatusCode, out)
	}
	run("multipart/small fields", []part{{"a", "", 5}, {"b", "", 0}, {"c", "", 100}}, "")
	run("multipart/file 1 MB", []part{{"title", "", 10}, {"f", "photo.bin", 1000000}}, "")
	run("multipart/boundary like data", []part{{"f", "x.bin", 70000}}, "0123456789")
	run("multipart/quoted filename", []part{{"f", `we"ird\name.txt`, 33}}, "")
	bs := *bigSize / 2
	t0 := time.Now()
	run("multipart/large file", []part{{"note", "", 20}, {"big", "big.bin", bs}, {"tail", "", 7}}, "")
	fmt.Printf("      multipart upload of %d MB streamed in %.1f s\n", bs/1000000, time.Since(t0).Seconds())

	// the other direction: a body written by tigr_http.multipart.MultipartWriter, read by Go
	r, err := c.Get(s.base + "/mpout")
	if err != nil {
		check("multipart/writer", false, "%v", err)
		return
	}
	b := readAll(r)
	_, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	mr := multipart.NewReader(bytes.NewReader(b), params["boundary"])
	p1, e1 := mr.NextPart()
	d1, _ := io.ReadAll(p1)
	p2, e2 := mr.NextPart()
	var d2 []byte
	if e2 == nil {
		d2, _ = io.ReadAll(p2)
	}
	_, e3 := mr.NextPart()
	check("multipart/writer read by Go", e1 == nil && e2 == nil && e3 == io.EOF && p1.FormName() == "greeting" && string(d1) == "hello" && p2.FormName() == "file" && p2.FileName() == `a "quoted".txt` && string(d2) == "file contents\r\nline 2" && p2.Header.Get("Content-Type") == "text/plain", "e %v %v %v name %q file %q", e1, e2, e3, p1.FormName(), p2.FileName())
}

func peak(s *server) int64 { return peakRSS(s.cmd.Process.Pid) }

func testLarge(s *server, c *http.Client, scratch string) {
	if !want("large") {
		return
	}
	n := *bigSize
	base := peak(s)
	// upload with Content-Length
	t0 := time.Now()
	r, err := do(c, "PUT", s.base+"/upload/big", map[string]string{"Content-Type": "application/octet-stream"}, &lenReader{&patReader{0, n}, n})
	if err != nil {
		check("large/upload content-length", false, "%v", err)
	} else {
		out := string(readAll(r))
		el := time.Since(t0).Seconds()
		check("large/upload content-length", r.StatusCode == 200 && strings.Contains(out, fmt.Sprintf(`"bytes":%d`, n)) && strings.Contains(out, fmt.Sprintf(`"adler":%d`, patAdler(n))), "status %d %s", r.StatusCode, out)
		fmt.Printf("      upload %d MB with Content-Length: %.1f s, %.0f MB/s\n", n/1000000, el, float64(n)/1e6/el)
	}
	// upload chunked (unknown length)
	t0 = time.Now()
	cn := n / 4
	r, err = do(c, "PUT", s.base+"/upload/chunked", nil, io.MultiReader(&patReader{0, cn}))
	if err != nil {
		check("large/upload chunked", false, "%v", err)
	} else {
		out := string(readAll(r))
		el := time.Since(t0).Seconds()
		check("large/upload chunked", r.StatusCode == 200 && strings.Contains(out, fmt.Sprintf(`"bytes":%d`, cn)) && strings.Contains(out, fmt.Sprintf(`"adler":%d`, patAdler(cn))), "status %d %s", r.StatusCode, out)
		fmt.Printf("      upload %d MB chunked: %.1f s, %.0f MB/s\n", cn/1000000, el, float64(cn)/1e6/el)
	}
	// upload to a file sink and compare hashes
	fn := n / 4
	r, err = do(c, "PUT", s.base+"/upload/sunk.bin?sink=file", nil, &lenReader{&patReader{0, fn}, fn})
	if err != nil {
		check("large/upload to file", false, "%v", err)
	} else {
		readAll(r)
		f, _ := os.Open(filepath.Join(scratch, "sunk.bin"))
		h1, h2 := sha256.New(), sha256.New()
		if f != nil {
			io.Copy(h1, f)
			f.Close()
		}
		io.Copy(h2, &patReader{0, fn})
		check("large/upload to file", r.StatusCode == 200 && f != nil && bytes.Equal(h1.Sum(nil), h2.Sum(nil)), "status %d", r.StatusCode)
	}
	// 100-continue accepted and refused
	r, err = do(c, "PUT", s.base+"/upload/e100", map[string]string{"Expect": "100-continue"}, &lenReader{&patReader{0, 200000}, 200000})
	if err == nil {
		out := string(readAll(r))
		check("large/expect-continue accepted", r.StatusCode == 200 && strings.Contains(out, `"bytes":200000`), "status %d %s", r.StatusCode, out)
	} else {
		check("large/expect-continue accepted", false, "%v", err)
	}
	r, err = do(c, "PUT", s.base+"/upload/e100", map[string]string{"Expect": "100-continue", "X-Refuse": "1"}, &lenReader{&patReader{0, 5000000}, 5000000})
	if err == nil {
		readAll(r)
		check("large/expect-continue refused", r.StatusCode == 413, "status %d", r.StatusCode)
	} else {
		check("large/expect-continue refused", false, "%v", err)
	}
	// download with Content-Length
	t0 = time.Now()
	r, err = c.Get(s.base + "/big/" + strconv.FormatInt(n, 10))
	if err != nil {
		check("large/download", false, "%v", err)
	} else {
		h := adler32.New()
		got, _ := io.Copy(h, r.Body)
		r.Body.Close()
		el := time.Since(t0).Seconds()
		check("large/download content-length", r.StatusCode == 200 && got == n && h.Sum32() == patAdler(n) && r.ContentLength == n, "status %d got %d cl %d", r.StatusCode, got, r.ContentLength)
		fmt.Printf("      download %d MB: %.1f s, %.0f MB/s\n", n/1000000, el, float64(n)/1e6/el)
	}
	dn := n / 4
	t0 = time.Now()
	r, err = c.Get(s.base + "/chunked/" + strconv.FormatInt(dn, 10))
	if err != nil {
		check("large/download chunked", false, "%v", err)
	} else {
		h := adler32.New()
		got, _ := io.Copy(h, r.Body)
		r.Body.Close()
		el := time.Since(t0).Seconds()
		check("large/download chunked", r.StatusCode == 200 && got == dn && h.Sum32() == patAdler(dn) && r.ContentLength == -1, "status %d got %d cl %d te %v", r.StatusCode, got, r.ContentLength, r.TransferEncoding)
		fmt.Printf("      download %d MB chunked: %.1f s, %.0f MB/s\n", dn/1000000, el, float64(dn)/1e6/el)
	}
	// a file served in pieces (3 MB, many times) and a Range into the middle of a big body
	r, err = c.Get(s.base + "/static/pattern.bin")
	if err == nil {
		h := adler32.New()
		got, _ := io.Copy(h, r.Body)
		r.Body.Close()
		check("large/static file", got == 3000000 && h.Sum32() == patAdler(3000000), "got %d", got)
	}
	pk := peak(s)
	limit := int64(160 * 1000 * 1000)
	check("large/memory stayed bounded", pk > 0 && pk < limit, "peak %d MB (baseline %d MB) for transfers of %d MB", pk/1000000, base/1000000, n/1000000)
	fmt.Printf("      server peak memory %d MB (at start %d MB)\n", pk/1000000, base/1000000)
}

type lenReader struct {
	io.Reader
	n int64
}

func (l *lenReader) Len() int { return int(l.n) }

func testLimits(s *server, c *http.Client) {
	if !want("limits") {
		return
	}
	addr := fmt.Sprintf("127.0.0.1:%d", s.port)
	// oversized head
	resp := rawExchange(addr, "GET /hello/x HTTP/1.1\r\nHost: x\r\nX-Big: "+strings.Repeat("a", 20000)+"\r\n\r\n", 2*time.Second)
	check("limits/head too large", strings.HasPrefix(resp, "HTTP/1.1 431") || strings.HasPrefix(resp, "HTTP/1.1 400"), "%.80q", resp)
	resp = rawExchange(addr, "GET /"+strings.Repeat("a", 9000)+" HTTP/1.1\r\nHost: x\r\n\r\n", 2*time.Second)
	check("limits/long request line", strings.HasPrefix(resp, "HTTP/1.1 414") || strings.HasPrefix(resp, "HTTP/1.1 431"), "%.80q", resp)
	// declared body above the stream cap: refused before any body is read
	t0 := time.Now()
	r, err := do(c, "PUT", s.base+"/upload/toolarge", nil, &lenReader{&patReader{0, 3000000}, 3000000})
	if err != nil {
		// the server may close right after the 413 while the client is still writing: also acceptable
		check("limits/body above cap", strings.Contains(err.Error(), "reset") || strings.Contains(err.Error(), "broken") || strings.Contains(err.Error(), "closed") || strings.Contains(err.Error(), "aborted"), "%v", err)
	} else {
		readAll(r)
		check("limits/body above cap", r.StatusCode == 413, "status %d", r.StatusCode)
	}
	_ = t0
	// slow head: 408 after head_timeout
	t0 = time.Now()
	resp = rawExchange(addr, "GET /hello/x HTTP/1.1\r\nHost: x\r\n", 4*time.Second)
	el := time.Since(t0)
	check("limits/slow head 408", strings.HasPrefix(resp, "HTTP/1.1 408") && el < 3*time.Second, "after %v: %.80q", el, resp)
	// slow body
	t0 = time.Now()
	resp = rawExchange(addr, "PUT /upload/slow HTTP/1.1\r\nHost: x\r\nContent-Length: 100\r\n\r\nabc", 4*time.Second)
	el = time.Since(t0)
	check("limits/slow body 408", (strings.HasPrefix(resp, "HTTP/1.1 408") || resp == "") && el < 3*time.Second, "after %v: %.80q", el, resp)
	// idle keep-alive connection is closed
	cn, err := net.Dial("tcp", addr)
	if err == nil {
		cn.Write([]byte("GET /hello/idle HTTP/1.1\r\nHost: x\r\n\r\n"))
		br := bufio.NewReader(cn)
		t0 = time.Now()
		cn.SetReadDeadline(time.Now().Add(5 * time.Second))
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				break
			}
			_ = line
		}
		el = time.Since(t0)
		cn.Close()
		check("limits/idle connection closed", el > 500*time.Millisecond && el < 3*time.Second, "closed after %v", el)
	}
	// max requests per connection: the last allowed response says close
	resp = rawExchange(addr, "GET /hello/1 HTTP/1.1\r\nHost: x\r\n\r\nGET /hello/2 HTTP/1.1\r\nHost: x\r\n\r\nGET /hello/3 HTTP/1.1\r\nHost: x\r\n\r\nGET /hello/4 HTTP/1.1\r\nHost: x\r\n\r\n", 2*time.Second)
	check("limits/max requests per connection", strings.Count(resp, "HTTP/1.1 200") == 3 && strings.Contains(resp, "Connection: close") && !strings.Contains(resp, "hello 4"), "%q", resp)
	// connection limit: the fifth connection gets 503 (limit 4); let lingering connections go first
	time.Sleep(1600 * time.Millisecond)
	var held []net.Conn
	for i := 0; i < 4; i++ {
		x, err := net.Dial("tcp", addr)
		if err == nil {
			held = append(held, x)
		}
	}
	time.Sleep(200 * time.Millisecond)
	resp = rawExchange(addr, "GET /hello/x HTTP/1.1\r\nHost: x\r\n\r\n", 2*time.Second)
	check("limits/connection limit 503", strings.HasPrefix(resp, "HTTP/1.1 503"), "%.80q", resp)
	for _, x := range held {
		x.Close()
	}
	time.Sleep(200 * time.Millisecond)
	resp = rawExchange(addr, "GET /hello/after HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n", 2*time.Second)
	check("limits/recovers after release", strings.Contains(resp, "hello after"), "%.80q", resp)
}

func testShutdown(s *server) {
	if !want("shutdown") {
		return
	}
	c := newClient()
	n := int64(30000000)
	r, err := c.Get(s.base + "/big/" + strconv.FormatInt(n, 10))
	if err != nil {
		check("shutdown/start download", false, "%v", err)
		return
	}
	buf := make([]byte, 100000)
	got, _ := io.ReadFull(r.Body, buf)
	q, err := http.Get(s.base + "/quit")
	if err == nil {
		io.Copy(io.Discard, q.Body)
		q.Body.Close()
	}
	check("shutdown/quit answered", err == nil && q.StatusCode == 200, "%v", err)
	time.Sleep(300 * time.Millisecond)
	_, derr := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", s.port), 500*time.Millisecond)
	check("shutdown/new connections refused", derr != nil, "dial succeeded")
	h := adler32.New()
	h.Write(buf[:got])
	rest, _ := io.Copy(h, r.Body)
	r.Body.Close()
	check("shutdown/running download completes", int64(got)+rest == n && h.Sum32() == patAdler(n), "got %d of %d", int64(got)+rest, n)
	done := make(chan struct{})
	go func() { s.cmd.Wait(); close(done) }()
	select {
	case <-done:
		check("shutdown/process exits", true, "")
	case <-time.After(8 * time.Second):
		s.cmd.Process.Kill()
		check("shutdown/process exits", false, "still running")
	}
}

// xorConn stands for the replaceable transport (TLS): every byte on the wire is xor 0x5a.
type xorConn struct{ net.Conn }

func (x xorConn) Read(b []byte) (int, error) {
	n, err := x.Conn.Read(b)
	for i := 0; i < n; i++ {
		b[i] ^= 0x5a
	}
	return n, err
}

func (x xorConn) Write(b []byte) (int, error) {
	c := make([]byte, len(b))
	for i := range b {
		c[i] = b[i] ^ 0x5a
	}
	return x.Conn.Write(c)
}

func testLayered(s *server) {
	if !want("layered") {
		return
	}
	tr := &http.Transport{DisableCompression: true, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return xorConn{c}, nil
	}}
	c := &http.Client{Transport: tr, Timeout: 60 * time.Second}
	r, err := c.Get(s.base + "/hello/layer")
	if err != nil {
		check("layered/hello", false, "%v", err)
		return
	}
	b := readAll(r)
	check("layered/hello through the replaced transport", r.StatusCode == 200 && string(b) == "hello layer\n", "status %d %q", r.StatusCode, b)
	body := patBytes(0, 50000)
	r, err = do(c, "POST", s.base+"/echo", nil, bytes.NewReader(body))
	if err == nil {
		got := readAll(r)
		check("layered/echo 50 KB", bytes.Equal(got, body), "len %d", len(got))
	} else {
		check("layered/echo 50 KB", false, "%v", err)
	}
	r, err = c.Get(s.base + "/big/5000000")
	if err == nil {
		h := adler32.New()
		n, _ := io.Copy(h, r.Body)
		r.Body.Close()
		check("layered/download 5 MB", n == 5000000 && h.Sum32() == patAdler(5000000), "got %d", n)
	} else {
		check("layered/download 5 MB", false, "%v", err)
	}
	r, err = do(c, "PUT", s.base+"/upload/layered", nil, &lenReader{&patReader{0, 3000000}, 3000000})
	if err == nil {
		out := string(readAll(r))
		check("layered/upload 3 MB streamed", strings.Contains(out, `"bytes":3000000`) && strings.Contains(out, fmt.Sprintf(`"adler":%d`, patAdler(3000000))), "%s", out)
	} else {
		check("layered/upload 3 MB streamed", false, "%v", err)
	}
	// plain bytes are not valid HTTP any more: the server must refuse them
	resp := rawExchange(fmt.Sprintf("127.0.0.1:%d", s.port), "GET /hello/x HTTP/1.1\r\nHost: x\r\n\r\n", 2*time.Second)
	check("layered/plain client refused", !strings.HasPrefix(resp, "HTTP/1.1 200"), "%.60q", resp)
}
// testTigrClient runs the Tigr client (tests/net_cli.tg) against a Go net/http server.
func testTigrClient() {
	if *cliExe == "" || !want("client") {
		return
	}
	n := *bigSize / 5
	mux := http.NewServeMux()
	mux.HandleFunc("/hello/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "hello %s\n", strings.TrimPrefix(r.URL.Path, "/hello/"))
	})
	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Write(b)
	})
	mux.HandleFunc("/big/", func(w http.ResponseWriter, r *http.Request) {
		sz, _ := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, "/big/"), 10, 64)
		w.Header().Set("Content-Length", strconv.FormatInt(sz, 10))
		io.Copy(w, &patReader{0, sz})
	})
	mux.HandleFunc("/upload", func(w http.ResponseWriter, r *http.Request) {
		h := adler32.New()
		got, _ := io.Copy(h, r.Body)
		fmt.Fprintf(w, "bytes=%d adler=%d", got, h.Sum32())
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		check("client/listen", false, "%v", err)
		return
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	defer srv.Close()
	cmd := exec.Command(*cliExe, fmt.Sprintf("url=http://%s", ln.Addr().String()), fmt.Sprintf("big=%d", n), fmt.Sprintf("adler=%d", patAdler(n)))
	out, err := cmd.CombinedOutput()
	sawDone := false
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case strings.HasPrefix(line, "ok "):
			check("tigr "+strings.TrimPrefix(line, "ok "), true, "")
		case strings.HasPrefix(line, "FAIL "):
			check("tigr "+strings.TrimPrefix(line, "FAIL "), false, "%s", line)
		case line == "done":
			sawDone = true
		case strings.HasPrefix(line, "      "):
			fmt.Println(line)
		}
	}
	check("tigr client finished", sawDone && err == nil, "err %v output %.300s", err, out)
}