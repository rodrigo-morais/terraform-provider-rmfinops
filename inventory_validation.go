package main

import (
	"net/url"
	"regexp"
	"strings"

	c "github.com/rodrigo-morais/terraform-provider-rmfinops/client"
)

var (
	selector        = regexp.MustCompile("^[a-zA-Z0-9_-]+(\\.[a-zA-Z0-9_-]+)*$").MatchString
	locationLabel   = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,62}$").MatchString
	locationSegment = regexp.MustCompile("^[a-zA-Z0-9_()-][a-zA-Z0-9_().-]{0,89}$").MatchString
)

func inventoryURL(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || strings.ContainsAny(raw, "{}\\") || strings.Contains(u.Path, "..") {
		return nil
	}
	return u
}

func exactTarget(id string) bool {
	if id == "" || len(id) > 1000 || strings.TrimSpace(id) != id || id == inventoryTarget || strings.ContainsAny(id, "*?#\\%{}\r\n\x00\t") || strings.Contains(id, "..") {
		return false
	}
	for part := range strings.SplitSeq(strings.TrimPrefix(id, "/"), "/") {
		if part == "" || part == "." {
			return false
		}
	}
	return true
}

func exactException(id string, located bool, u *url.URL) bool {
	if !located {
		return exactTarget(id)
	}
	location, target, ok := strings.Cut(id, "|")
	if !ok || !exactTarget(target) || strings.Contains(target, "|") {
		return false
	}
	// A name embedded in a hostname must fit in one DNS label. A path
	// segment may contain additional characters but cannot escape its path.
	return locationLabel(location) || strings.Contains(u.Path, "/__region__/") && !strings.Contains(u.Host, "__region__") &&
		locationSegment(location) && !strings.Contains(location, "..") && !strings.HasSuffix(location, ".")
}

// Check the structure at plan time. Validation of grants, endpoints, service
// capabilities and actual discovery results belongs to the controller.
func inventoryIssue(i *c.ResourceInventory) string {
	located := i.LocationURL != ""
	expanded := strings.ReplaceAll(i.Url, "{region}", "__region__")
	u := inventoryURL(expanded)
	if u == nil || len(i.Url) > 2048 || located != (expanded != i.Url) {
		return "Use an HTTPS list URL with no embedded credentials or fragment. Use {region} exactly when location discovery is configured."
	}
	if !selector(i.Rows) || !selector(i.Key) {
		return "rows and key must be nonempty dot-separated field paths."
	}
	if located {
		if inventoryURL(i.LocationURL) == nil || len(i.LocationURL) > 2048 || i.LocationMethod != "GET" && i.LocationMethod != "POST" || !selector(i.Locations) || !selector(i.LocationKey) {
			return "Location discovery requires an HTTPS location_url, GET or POST location_method, locations and location_key."
		}
		if (i.LocationStatus == "") != (i.IncludedStatuses == "") || i.LocationStatus != "" && !selector(i.LocationStatus) ||
			(i.LocationService == "") != (i.LocationRegion == "") || i.LocationToken != "" && !selector(i.LocationToken) {
			return "Pair location_status with included_statuses, and location_service with location_region. Use field paths for location_status and location_token."
		}
	} else if i.LocationMethod != "" || i.Locations != "" || i.LocationKey != "" || i.LocationStatus != "" || i.IncludedStatuses != "" || i.LocationService != "" || i.LocationRegion != "" || i.LocationToken != "" {
		return "Location discovery options require location_url."
	}
	switch i.Pagination {
	case "none":
		if i.Next != "" || i.Parameter != "" {
			return "Omit next and parameter when pagination is none."
		}
	case "next-link":
		if !selector(i.Next) || i.Parameter != "" {
			return "Next-link pagination requires next and no parameter."
		}
	case "cursor":
		if !selector(i.Next) || !selector(i.Parameter) || u.Query().Has(i.Parameter) {
			return "Cursor pagination requires next and a parameter absent from the URL query."
		}
	default:
		return "Use none, cursor or next-link for pagination."
	}
	if p := i.ResourcePattern; p != "" {
		sample := strings.ReplaceAll(strings.Replace(p, "{target}", "sample", 1), "{region}", "region")
		if strings.Count(p, "{target}") != 1 || !exactTarget(sample) || !located && strings.Contains(p, "{region}") {
			return "resource_pattern requires exactly one {target} and may include {region} with location discovery."
		}
	}
	seen := make(map[string]bool, len(i.Exceptions))
	for _, id := range i.Exceptions {
		if seen[id] || !exactException(id, located, u) {
			return "Exceptions must be unique, exact resource IDs. Use location|identifier for location discovery."
		}
		seen[id] = true
	}
	return ""
}
