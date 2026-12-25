// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"html/template"
	"testing"
)

// signInTemplate is the sign-in page as a template. html/template picks the escaping for each
// place by itself, so it is the reference for what render writes by hand. When you change the
// page, change both.
var signInTemplate = template.Must(template.New("signin").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="referrer" content="no-referrer">
{{- if .Continue}}
<meta http-equiv="refresh" content="0;url={{.Continue}}">
{{- end}}
<title>Connect to inbAI</title>
<style>
body { font-family: system-ui, sans-serif; margin: 0; background: #f6f6f4; color: #1d1d1b; }
main { max-width: 28rem; margin: 3rem auto; padding: 2rem; background: #fff; border: 1px solid #ddd; border-radius: 8px; }
h1 { font-size: 1.4rem; margin-top: 0; }
.message { padding: .75rem; border: 1px solid #c33; border-radius: 4px; background: #fdf0f0; }
label { display: block; font-weight: 600; margin: 1.25rem 0 .4rem; }
input[type=text] { box-sizing: border-box; width: 100%; padding: .6rem; font-size: 1.1rem; font-family: ui-monospace, monospace; letter-spacing: .05em; }
button { margin-top: 1rem; padding: .6rem 1.2rem; font-size: 1rem; }
.note { color: #555; font-size: .9rem; }
</style>
</head>
<body>
<main>
<h1>Connect to inbAI</h1>
{{- if .Message}}
<p class="message" role="alert">{{.Message}}</p>
{{- end}}
{{- if .Form}}
<p>{{if .ClientHost}}An app from <strong>{{.ClientHost}}</strong>{{else}}An app that registered with this server{{end}} asks to connect to the inbAI server at <strong>{{.ServerHost}}</strong>. With the connect code, the connection gets an agent of its own, with no access to any other agent's inboxes. With a reconnect code, it gets back the agent the code was made for.</p>
<p>When you connect, you are sent back to <strong>{{.RedirectHost}}</strong>.</p>
<form method="post" action="{{.Action}}">
{{- range .Fields}}
<input type="hidden" name="{{.Name}}" value="{{.Value}}">
{{- end}}
<label for="code">Connect code or reconnect code</label>
<input id="code" name="code" type="text" autocomplete="off" autocapitalize="characters" spellcheck="false" maxlength="64" required autofocus>
<button type="submit">Connect</button>
</form>
<p class="note">The person who runs this server gives out both codes. Enter one only if you started this connection yourself.</p>
{{- end}}
{{- if .Continue}}
<p>You are being sent back to <strong>{{.RedirectHost}}</strong>.</p>
<p><a href="{{.Continue}}">Continue</a> if nothing happens.</p>
{{- end}}
</main>
</body>
</html>
`))

func TestSignInPageMatchesItsTemplate(t *testing.T) {
	values := []string{
		"",
		"mail.example.com",
		"[::1]:8787",
		"This server does not accept the app that sent you here: \"a\" & 'b' <c>.",
		`"><b>x</b>`,
		"&amp; &#34; &lt",
		"a+b=c d\te\r\nf",
		"{{.Action}} ` $ \\ /",
		"\x00 \x01 \x7f \xff\xfe \u2028 \ufeff",
		"r\u00f8dgr\u00f8d \u4f60\u597d \U0001f600",
	}
	links := []string{
		"https://claude.ai/api/mcp/auth_callback?code=a%2Bb&iss=https%3A%2F%2Fmail.example.com&state=st-123",
		"http://127.0.0.1:8787/oauth/authorize",
		"http://[::1]:5000/cb?x=1",
		"HTTPS://Mail.Example.com/oauth/authorize",
		"https://a.example/\"'<>()!*;,@$~_.-[]{}|\\^`?a=b+c&&d#e",
		"https://a.example/%zz%4%41%%%",
		"https://a.example/ \t\r\n\x00\x7f\xffr\u00f8d",
	}
	var pages []signInPage
	for i, v := range values {
		next := values[(i+1)%len(values)]
		for _, link := range links {
			fields := []pageField{{Name: "state", Value: v}, {Name: v, Value: next}}
			pages = append(pages,
				signInPage{Message: v},
				signInPage{Message: v, Form: true, Action: link, ClientHost: next, ServerHost: v, RedirectHost: next, Fields: fields},
				signInPage{Form: true, Action: link, ClientHost: v, ServerHost: next, RedirectHost: v},
				signInPage{RedirectHost: v, Continue: link},
				signInPage{Message: next, Form: true, Action: link, RedirectHost: v, Fields: fields, Continue: link},
			)
		}
	}
	for _, page := range pages {
		var want bytes.Buffer
		if err := signInTemplate.Execute(&want, page); err != nil {
			t.Fatal(err)
		}
		if got := page.render(); !bytes.Equal(got, want.Bytes()) {
			t.Fatalf("page %+v\ngot  %q\nwant %q", page, got, want.Bytes())
		}
	}
}

func TestSignInPageLinksOnlyToWebAddresses(t *testing.T) {
	for _, raw := range []string{"", "/oauth/authorize", "//a.example/", "mailto:a@example.com", "javascript:void(0)", "data:text/html,x", " https://a.example/", "https:a.example", "ftp://a.example/", "javascript://a.example/%0ax"} {
		if got := pageLink(raw); got != "#" {
			t.Errorf("%q: link %q, want #", raw, got)
		}
		if page := (signInPage{Continue: raw}).render(); bytes.Contains(page, []byte("http-equiv")) {
			t.Errorf("%q: the page sends the browser on by itself", raw)
		}
	}
}
