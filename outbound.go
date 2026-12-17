package main

// Every server ARW may contact, and the guard that enforces it. A request to
// any other server fails before it leaves the computer, including one reached
// through a redirect. The browser gets the same rule for what a page may load.
//
// Before you add a server, find out who runs it and in which country, and add
// it to the table in SECURITY.md. A search can show where someone lives or
// plans to live.

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// appServers are the servers the app itself contacts. A leading dot allows
// every name under that domain.
var appServers = []string{
	"api.adzuna.com",
	"api.lever.co",
	"api.open-meteo.com",
	"api.usa.gov",
	"api.zippopotam.us",
	"boards-api.greenhouse.io",
	"data.usajobs.gov",
	"geocoding-api.open-meteo.com",
	"nces.ed.gov",
	"overpass-api.de",
	"tigerweb.geo.census.gov",
	"www.realtor.com",
	".myworkdayjobs.com",
}

// pageServers are the servers a page may load pictures from: the map's tiles
// and the photos of homes for sale. Pages may load nothing else from outside.
var pageServers = []string{
	"basemap.nationalmap.gov",
	"hazards.fema.gov",
	"tile.openstreetmap.org",
	"*.rdcpix.com",
}

// pagePolicy is the Content-Security-Policy every page is served with.
var pagePolicy = "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob: https://" + strings.Join(pageServers, " https://") + "; " +
	"frame-ancestors 'none'; base-uri 'self'; form-action 'self'; object-src 'none'"

func serverAllowed(host string) bool {
	for _, s := range appServers {
		if host == s || strings.HasPrefix(s, ".") && strings.HasSuffix(host, s) {
			return true
		}
	}
	return false
}

type approvedOnly struct{ next http.RoundTripper }

func (t approvedOnly) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || !serverAllowed(r.URL.Hostname()) {
		return nil, fmt.Errorf("ARW does not contact %s: it is not on the approved list", r.URL.Host)
	}
	return t.next.RoundTrip(r)
}

// outboundClient is the only way ARW contacts another computer.
func outboundClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: approvedOnly{http.DefaultTransport}}
}
