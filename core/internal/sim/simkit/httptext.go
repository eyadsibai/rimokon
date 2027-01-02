//go:build linux || darwin

package simkit

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
	"github.com/eyadsibai/rimokon/core/internal/shared/weburl"
)

// Latin1 decodes the bytes in a request line or header as ISO-8859-1.
func Latin1(b string) string {
	r := make([]rune, len(b))
	for i := range len(b) {
		r[i] = rune(b[i])
	}
	return string(r)
}

// XMLQuoteAttr escapes and quotes an XML attribute. It uses single quotes when
// the value contains double quotes and no single quote.
func XMLQuoteAttr(s string) string {
	s = strings.NewReplacer("&", "&amp;", ">", "&gt;", "<", "&lt;", "\n", "&#10;", "\r", "&#13;", "\t", "&#9;").Replace(s)
	if strings.Contains(s, `"`) {
		if strings.Contains(s, "'") {
			return `"` + strings.ReplaceAll(s, `"`, "&quot;") + `"`
		}
		return "'" + s + "'"
	}
	return `"` + s + `"`
}

// ParseQSL splits pairs at &, turns + into a space and decodes percent escapes.
// It skips missing or empty values and keeps the last value of each name.
func ParseQSL(query string) map[string]string {
	q := map[string]string{}
	for _, pair := range strings.Split(query, "&") {
		name, value, ok := strings.Cut(pair, "=")
		if !ok || value == "" {
			continue
		}
		q[weburl.Unquote(strings.ReplaceAll(name, "+", " "))] = weburl.Unquote(strings.ReplaceAll(value, "+", " "))
	}
	return q
}

// Unsupported sends 501 and closes the connection. HEAD gets only the headers.
func Unsupported(w http.ResponseWriter, method, server string) {
	conn, brw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		panic(http.ErrAbortHandler)
	}
	defer conn.Close()
	message := "Unsupported method (" + textfmt.Repr(method) + ")"
	body := fmt.Sprintf(errorPage, 501, EscapeXML(message), 501, "Server does not support this operation")
	fmt.Fprintf(brw, "HTTP/1.1 501 %s\r\nServer: %s\r\nConnection: close\r\nContent-Type: text/html;charset=utf-8\r\n"+
		"Content-Length: %d\r\n\r\n", message, server, len(body))
	if method != "HEAD" {
		brw.WriteString(body)
	}
	brw.Flush()
}

// Keep the exact HTML that the recorded 501 replies use.
const errorPage = `<!DOCTYPE HTML>
<html lang="en">
    <head>
        <meta charset="utf-8">
        <style type="text/css">
            :root {
                color-scheme: light dark;
            }
        </style>
        <title>Error response</title>
    </head>
    <body>
        <h1>Error response</h1>
        <p>Error code: %d</p>
        <p>Message: %s.</p>
        <p>Error code explanation: %d - %s.</p>
    </body>
</html>
`
