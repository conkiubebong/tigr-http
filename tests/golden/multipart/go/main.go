// Reference for tigr_http.multipart: Go mime/multipart reads every case of cases.tsv.
// Usage (from this folder): go run . ../cases.tsv ../go.tsv
package main

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/textproto"
	"os"
	"sort"
	"strings"
)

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
	sc.Buffer(make([]byte, 1<<24), 1<<24)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p := strings.Split(line, "\t")
		id, boundary := p[0], p[1]
		body := []byte{}
		if len(p) > 2 {
			body, _ = hex.DecodeString(p[2])
		}
		fmt.Fprintf(out, "%s\n", id)
		r := multipart.NewReader(bytes.NewReader(body), boundary)
		end := "END"
		for {
			part, err := r.NextRawPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				end = "ERR"
				break
			}
			data, rerr := io.ReadAll(part)
			disp, params, derr := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
			name := ""
			if derr == nil && disp == "form-data" {
				name = params["name"]
			}
			filename := ""
			if derr == nil {
				filename = params["filename"]
			}
			var keys []string
			for k := range part.Header {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			var hs []string
			for _, k := range keys {
				hs = append(hs, k+"="+strings.Join(part.Header[textproto.CanonicalMIMEHeaderKey(k)], "~"))
			}
			fmt.Fprintf(out, "P\t%s\t%s\t%s\t%s\t%s\n", hex.EncodeToString([]byte(name)), hex.EncodeToString([]byte(filename)), hex.EncodeToString([]byte(part.Header.Get("Content-Type"))), hex.EncodeToString([]byte(strings.Join(hs, "||"))), hex.EncodeToString(data))
			if rerr != nil {
				end = "ERR"
				break
			}
		}
		fmt.Fprintf(out, "%s\n", end)
	}
}