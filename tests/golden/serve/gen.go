// Reference for tigr_http.serve: runs net/http.ServeContent on every case of cases.tsv
// and prints what it decided. Usage: go run . cases.tsv go.tsv
package main

import (
	"bytes"
	"bufio"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func content(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i % 251)
	}
	return b
}

func main() {
	f, err := os.Open(os.Args[1])
	if err != nil {
		panic(err)
	}
	out, err := os.Create(os.Args[2])
	if err != nil {
		panic(err)
	}
	defer out.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	boundaryRe := regexp.MustCompile(`boundary=([0-9a-f]+)`)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p := strings.Split(line, "\t")
		id, method, size, mod, etag, ctype, hdrs := p[0], p[1], p[2], p[3], p[4], p[5], p[6]
		n, _ := strconv.Atoi(size)
		m, _ := strconv.ParseInt(mod, 10, 64)
		req := httptest.NewRequest(method, "/f", nil)
		if hdrs != "" {
			for _, h := range strings.Split(hdrs, "||") {
				k, v, _ := strings.Cut(h, ":")
				req.Header.Add(k, v)
			}
		}
		rec := httptest.NewRecorder()
		if etag != "-" {
			rec.Header().Set("ETag", etag)
		}
		if ctype != "-" {
			rec.Header().Set("Content-Type", ctype)
		}
		var mt time.Time
		if m != 0 {
			mt = time.Unix(m, 0)
		}
		http.ServeContent(rec, req, "x.bin", mt, bytes.NewReader(content(n)))
		res := rec.Result()
		body := rec.Body.Bytes()
		ct := res.Header.Get("Content-Type")
		bs := ""
		if mm := boundaryRe.FindStringSubmatch(ct); mm != nil {
			bs = mm[1]
			ct = strings.Replace(ct, bs, strings.Repeat("B", len(bs)), 1)
			body = bytes.ReplaceAll(body, []byte(bs), []byte(strings.Repeat("B", len(bs))))
		}
		var hs []string
		for _, k := range []string{"Content-Length", "Content-Range", "ETag", "Last-Modified", "Accept-Ranges"} {
			if v := res.Header.Get(k); v != "" {
				hs = append(hs, k+"="+v)
			}
		}
		hs = append(hs, "Content-Type="+ct)
		fmt.Fprintf(out, "%s\t%d\t%s\t%s\n", id, res.StatusCode, strings.Join(hs, "||"), hex.EncodeToString(body))
	}
}