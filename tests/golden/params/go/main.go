// Reference for tigr_http.params: Go mime.ParseMediaType. Usage: go run . ../cases.txt ../go.txt
package main

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"mime"
	"os"
	"sort"
	"strings"
)

func main() {
	f, _ := os.Open(os.Args[1])
	out, _ := os.Create(os.Args[2])
	defer out.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.ReplaceAll(sc.Text(), `\r`, "\r")
		mt, params, err := mime.ParseMediaType(line)
		var keys []string
		for k := range params {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var ps []string
		for _, k := range keys {
			ps = append(ps, hex.EncodeToString([]byte(k))+"="+hex.EncodeToString([]byte(params[k])))
		}
		ok := "ok"
		if err != nil {
			ok = "err"
		}
		fmt.Fprintf(out, "%s\t%s\t%s\n", ok, hex.EncodeToString([]byte(mt)), strings.Join(ps, ";"))
	}
}