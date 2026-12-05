// initbig: std tier. It imports large packages and does almost no work, so its run time is the
// start time of a program with their package initialization (net/http, crypto/tls,
// encoding/json, text/template, regexp).
package main

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"text/template"
)

func main() {
	b, _ := json.Marshal(map[string]int{"status": http.StatusOK})
	t := template.Must(template.New("x").Parse("{{.}}\n"))
	t.Execute(os.Stdout, string(b))
	fmt.Println(tls.VersionName(tls.VersionTLS13), regexp.MustCompile("a+").MatchString("caab"), http.DefaultClient.Timeout)
}
