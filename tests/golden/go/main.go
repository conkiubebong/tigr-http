// Golden vector generator: parses every case of ../cases.tsv with Go net/http
// and prints one result line per case. Run: go run . ../cases.tsv > ../go.tsv
package main

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
)

func headers(h http.Header) string {
	names := make([]string, 0, len(h))
	for k := range h {
		names = append(names, k)
	}
	sort.Strings(names)
	parts := []string{}
	for _, k := range names {
		vals := make([]string, 0, len(h[k]))
		for _, v := range h[k] {
			vals = append(vals, hex.EncodeToString([]byte(v)))
		}
		parts = append(parts, strings.ToLower(k)+"="+strings.Join(vals, "+"))
	}
	return strings.Join(parts, ",")
}

func main() {
	f, err := os.Open(os.Args[1])
	if err != nil {
		panic(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		p := strings.Split(sc.Text(), "\t")
		name, kind := p[0], p[1]
		data, _ := hex.DecodeString(p[2])
		br := bufio.NewReaderSize(bytes.NewReader(data), 1<<16)
		switch kind {
		case "req", "msg":
			req, err := http.ReadRequest(br)
			if err != nil {
				fmt.Printf("%s\terr\n", name)
				continue
			}
			consumed := len(data) - br.Buffered()
			line := fmt.Sprintf("ok|%s|%s|%d|%d|%s", req.Method, hex.EncodeToString([]byte(req.RequestURI)), req.ProtoMinor, consumed, headers(req.Header))
			if kind == "msg" {
				body, berr := io.ReadAll(req.Body)
				if berr != nil {
					line += "|bodyerr"
				} else {
					line += fmt.Sprintf("|body=%s|rest=%d", hex.EncodeToString(body), br.Buffered())
				}
			}
			fmt.Printf("%s\t%s\n", name, line)
		case "resp":
			resp, err := http.ReadResponse(br, nil)
			if err != nil {
				fmt.Printf("%s\terr\n", name)
				continue
			}
			consumed := len(data) - br.Buffered()
			reason := strings.TrimPrefix(resp.Status, fmt.Sprintf("%03d", resp.StatusCode))
			reason = strings.TrimPrefix(reason, " ")
			fmt.Printf("%s\tok|%d|%s|%d|%d|%s\n", name, resp.StatusCode, hex.EncodeToString([]byte(reason)), resp.ProtoMinor, consumed, headers(resp.Header))
		}
	}
}
