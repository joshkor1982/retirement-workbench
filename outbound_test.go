package main

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestOnlyApprovedServersAreContacted(t *testing.T) {
	var sent []string
	c := outboundClient(time.Second)
	c.Transport = approvedOnly{roundTrip(func(r *http.Request) (*http.Response, error) {
		sent = append(sent, r.URL.Host)
		// Every approved server tries to pass the request on to one that is not.
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://elsewhere.example/"}}, Body: http.NoBody, Request: r}, nil
	})}
	for _, u := range []string{
		"https://elsewhere.example/api/interpreter",
		"https://overpass-api.de.example.com/",
		"https://evilmyworkdayjobs.com/",
		"https://user@elsewhere.example/?overpass-api.de",
		"http://overpass-api.de/", // not encrypted
	} {
		if _, err := c.Get(u); err == nil || !strings.Contains(err.Error(), "approved list") {
			t.Errorf("%s was not refused: %v", u, err)
		}
	}
	if len(sent) != 0 {
		t.Fatalf("requests left the computer: %v", sent)
	}
	if _, err := c.Get("https://overpass-api.de/api/interpreter"); err == nil || !strings.Contains(err.Error(), "approved list") {
		t.Errorf("the redirect was not refused: %v", err)
	}
	if strings.Join(sent, " ") != "overpass-api.de" {
		t.Errorf("sent to %v, want the first server only", sent)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Nothing may reach the network around the guard, and the security policy
// must name every server on the list.
func TestNothingGoesAroundTheApprovedList(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	direct := regexp.MustCompile(`&http\.Client\{|http\.(Get|Post|PostForm|Head|DefaultClient)\b|net\.Dial|tls\.Dial`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "outbound.go" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			// main.go asks a running ARW on this computer whether it is healthy.
			if direct.MatchString(line) && !strings.Contains(line, "/healthz") {
				t.Errorf("%s:%d contacts the network directly; use outboundClient: %s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
	policy, err := os.ReadFile("SECURITY.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range append(append([]string{}, appServers...), pageServers...) {
		if !strings.Contains(string(policy), strings.TrimLeft(s, "*.")) {
			t.Errorf("SECURITY.md does not list %s", s)
		}
	}
}
