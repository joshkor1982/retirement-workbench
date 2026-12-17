package main

// Nearby offices for Agents & Lenders: real-estate brokerages, banks, and
// credit unions around your Housing ZIP code, from OpenStreetMap (free, no
// key, ODbL). These are offices, not individual agents: OpenStreetMap knows a
// brokerage's name, address, and sometimes its phone and website. Each card
// can be tracked, which copies it into your Agents or Lenders list.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

type NearbyOffice struct {
	Name, Kind, Address, Phone, Website string
	Miles                               float64
	Branches                            int  // offices of the same name nearby
	Tracked                             bool // already on your list
}

const nearbyRadiusM = 25000 // about 15 miles

// overpassFunc and teamGeocode are the network calls, swapped out in tests.
var (
	overpassFunc = overpassQuery
	teamGeocode  = wxGeocode
)

// overpassURL is the only place-search server ARW uses, run by the German
// OpenStreetMap community. A query carries the area you are searching, so do
// not add a mirror without checking who runs it and in which country.
const overpassURL = "https://overpass-api.de/api/interpreter?data="

// overpassQuery runs one Overpass query and caches the answer for a day. Busy
// replies (429, 504) usually clear within seconds, so it tries three times.
func overpassQuery(q string) ([]byte, error) {
	var body []byte
	var err error
	for range 3 {
		u := overpassURL + url.QueryEscape(q)
		if body, err = getJSON(u, 24*time.Hour); err == nil {
			// A query that runs out of time still answers 200, with a
			// remark and no places. Never keep that for a day.
			var r struct{ Remark string }
			if json.Unmarshal(body, &r) == nil && strings.Contains(r.Remark, "error") {
				mapMu.Lock()
				delete(mapCache, u)
				mapMu.Unlock()
				err = fmt.Errorf("overpass: %s", r.Remark)
				continue
			}
			return body, nil
		}
		time.Sleep(1500 * time.Millisecond)
	}
	return nil, fmt.Errorf("OpenStreetMap's free place search is busy right now. Reload the page in a minute")
}

// homebuilder spots a builder's sales office, which OpenStreetMap often tags
// as a real-estate office but is not an agent who can represent you.
func homebuilder(name string) bool {
	n := strings.ToLower(name)
	return strings.Contains(n, "homebuild") || strings.Contains(n, "builder") || strings.Contains(n, " homes at ")
}

func lenderKind(name string) string {
	n := strings.ToLower(name)
	if strings.Contains(n, "credit union") || strings.HasSuffix(n, " fcu") || strings.Contains(n, "federal cu") {
		return "Credit union"
	}
	if strings.Contains(n, "mortgage") || strings.Contains(n, "lending") || strings.Contains(n, "home loans") {
		return "Mortgage company"
	}
	return "Bank"
}

// nearbyOffices finds offices of one kind ("agents" or "lenders") around a
// point, one card per name (the closest office), closest first.
func nearbyOffices(kind string, lat, lon float64) ([]NearbyOffice, error) {
	around := fmt.Sprintf("(around:%d,%.4f,%.4f)", nearbyRadiusM, lat, lon)
	var sel []string
	if kind == "agents" {
		sel = []string{`nwr["office"="estate_agent"]`, `nwr["shop"="estate_agent"]`}
	} else {
		// OpenStreetMap tags credit unions as banks too.
		sel = []string{`nwr["amenity"="bank"]`}
	}
	q := "[out:json][timeout:25];("
	for _, s := range sel {
		q += s + around + ";"
	}
	q += ");out center tags 300;"
	body, err := overpassFunc(q)
	if err != nil {
		return nil, err
	}
	var res struct {
		Elements []struct {
			Lat, Lon float64
			Center   *struct{ Lat, Lon float64 }
			Tags     map[string]string
		}
	}
	if json.Unmarshal(body, &res) != nil {
		return nil, fmt.Errorf("the OpenStreetMap service sent an unreadable reply")
	}
	byName := map[string]*NearbyOffice{}
	var order []string
	for _, e := range res.Elements {
		t := e.Tags
		// OpenStreetMap separates several values with ";": keep the first.
		name, _, _ := strings.Cut(cmpOr(t["name"], t["brand"]), ";")
		name = strings.TrimSpace(name)
		if name == "" || (kind == "agents" && homebuilder(name)) {
			continue
		}
		la, lo := e.Lat, e.Lon
		if e.Center != nil {
			la, lo = e.Center.Lat, e.Center.Lon
		}
		o := NearbyOffice{
			Name:    name,
			Address: officeAddress(t),
			Phone:   cmpOr(t["phone"], t["contact:phone"]),
			Website: webURL(cmpOr(t["website"], t["contact:website"])),
			Miles:   math.Round(milesBetween(lat, lon, la, lo)*10) / 10,
		}
		if kind == "agents" {
			o.Kind = "Brokerage"
		} else {
			o.Kind = lenderKind(name)
		}
		// "Regions" and "Regions Bank" are the same bank.
		key := strings.TrimSuffix(strings.ToLower(name), " bank")
		if have, ok := byName[key]; ok {
			have.Branches++
			// Keep the closest office, but fill in a phone or website from
			// another branch when the closest one has none.
			if o.Miles < have.Miles {
				o.Branches, o.Phone, o.Website = have.Branches, cmpOr(o.Phone, have.Phone), cmpOr(o.Website, have.Website)
				*have = o
			} else {
				have.Phone, have.Website = cmpOr(have.Phone, o.Phone), cmpOr(have.Website, o.Website)
			}
			continue
		}
		o.Branches = 1
		byName[key] = &o
		order = append(order, key)
	}
	out := make([]NearbyOffice, 0, len(order))
	for _, k := range order {
		out = append(out, *byName[k])
	}
	slices.SortStableFunc(out, func(a, b NearbyOffice) int {
		switch {
		case a.Miles < b.Miles:
			return -1
		case a.Miles > b.Miles:
			return 1
		}
		return 0
	})
	return out, nil
}

// officeAddress is "number street, city", or "" when no street is mapped (a
// house number alone is no help).
func officeAddress(t map[string]string) string {
	if t["addr:street"] == "" {
		return ""
	}
	a := strings.TrimSpace(t["addr:housenumber"] + " " + t["addr:street"])
	if c := t["addr:city"]; c != "" {
		a += ", " + c
	}
	return a
}

// nearbyShown is how many cards of each kind show before "Show more".
const nearbyShown = 8

func splitShown(all []NearbyOffice) (shown, more []NearbyOffice) {
	if len(all) <= nearbyShown {
		return all, nil
	}
	return all[:nearbyShown], all[nearbyShown:]
}

// homeTeamNearby renders the nearby-office cards as a fragment the page loads
// after it opens, so a slow OpenStreetMap answer never holds up the page.
func (s *Server) homeTeamNearby(w http.ResponseWriter, r *http.Request) {
	st := s.store.snapshot()
	zip := homeZip(st)
	data := map[string]any{"Zip": zip}
	if zip != "" {
		place, err := teamGeocode(zip)
		if err != nil {
			data["Err"] = err.Error()
		} else {
			data["Place"] = place.Label
			var agents, lenders []NearbyOffice
			var aerr, lerr error
			var wg sync.WaitGroup
			wg.Add(2)
			go func() { defer wg.Done(); agents, aerr = nearbyOffices("agents", place.Lat, place.Lon) }()
			go func() { defer wg.Done(); lenders, lerr = nearbyOffices("lenders", place.Lat, place.Lon) }()
			wg.Wait()
			for i := range agents {
				for _, a := range st.Agents {
					agents[i].Tracked = agents[i].Tracked || sameCondition(a.Name, agents[i].Name) || sameCondition(a.Brokerage, agents[i].Name)
				}
			}
			for i := range lenders {
				for _, l := range st.Lenders {
					lenders[i].Tracked = lenders[i].Tracked || sameCondition(l.Name, lenders[i].Name)
				}
			}
			data["Agents"], data["Lenders"] = agents, lenders
			data["AgentsShown"], data["AgentsMore"] = splitShown(agents)
			data["LendersShown"], data["LendersMore"] = splitShown(lenders)
			if aerr != nil {
				data["Err"] = aerr.Error()
			} else if lerr != nil {
				data["Err"] = lerr.Error()
			}
		}
	}
	var buf bytes.Buffer
	if err := s.tmpl.ExecuteTemplate(&buf, "team-nearby", data); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}
