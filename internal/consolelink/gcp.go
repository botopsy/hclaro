package consolelink

import (
	"net/url"
	"regexp"
	"strings"
)

var (
	gcpProjectRe = regexp.MustCompile(`^[a-z][a-z0-9.:-]{3,62}$`)
	gcpNameRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]{0,254}$`)
	gcpPlaceRe   = regexp.MustCompile(`^[a-z]+(-[a-z0-9]+)+$`)
)

const gcpRoot = "https://console.cloud.google.com"

// gcpRow names the attributes a type's URL needs and builds it from them in that order.
// shortcut: a fixed table; types without a row get no link (Google has no ARN-style generic link).
type gcpRow struct {
	need  []string // attribute names; "project" is always required and added first
	build func(v []string) string
}

func q(project string) string { return "?project=" + e(project) }

var gcpTable = map[string]gcpRow{
	"google_compute_instance": {[]string{"zone", "name"}, func(v []string) string {
		return "/compute/instancesDetail/zones/" + e(v[1]) + "/instances/" + e(v[2]) + q(v[0])
	}},
	"google_compute_disk": {[]string{"zone", "name"}, func(v []string) string {
		return "/compute/disksDetail/zones/" + e(v[1]) + "/disks/" + e(v[2]) + q(v[0])
	}},
	"google_compute_network":       {[]string{"name"}, func(v []string) string { return "/networking/networks/details/" + e(v[1]) + q(v[0]) }},
	"google_compute_subnetwork":    {[]string{"region", "name"}, func(v []string) string { return "/networking/subnetworks/details/" + e(v[1]) + "/" + e(v[2]) + q(v[0]) }},
	"google_compute_firewall":      {[]string{"name"}, func(v []string) string { return "/networking/firewalls/details/" + e(v[1]) + q(v[0]) }},
	"google_storage_bucket":        {[]string{"name"}, func(v []string) string { return "/storage/browser/" + e(v[1]) + q(v[0]) }},
	"google_sql_database_instance": {[]string{"name"}, func(v []string) string { return "/sql/instances/" + e(v[1]) + "/overview" + q(v[0]) }},
	"google_container_cluster": {[]string{"location", "name"}, func(v []string) string {
		return "/kubernetes/clusters/details/" + e(v[1]) + "/" + e(v[2]) + "/details" + q(v[0])
	}},
	"google_cloudfunctions_function": {[]string{"region", "name"}, func(v []string) string { return "/functions/details/" + e(v[1]) + "/" + e(v[2]) + q(v[0]) }},
	"google_cloud_run_service":       {[]string{"location", "name"}, func(v []string) string { return "/run/detail/" + e(v[1]) + "/" + e(v[2]) + "/metrics" + q(v[0]) }},
	"google_cloud_run_v2_service":    {[]string{"location", "name"}, func(v []string) string { return "/run/detail/" + e(v[1]) + "/" + e(v[2]) + "/metrics" + q(v[0]) }},
	"google_pubsub_topic":            {[]string{"name"}, func(v []string) string { return "/cloudpubsub/topic/detail/" + e(v[1]) + q(v[0]) }},
	"google_service_account":         {[]string{"email"}, func(v []string) string { return "/iam-admin/serviceaccounts/details/" + e(v[1]) + q(v[0]) }},
	"google_secret_manager_secret":   {[]string{"secret_id"}, func(v []string) string { return "/security/secret-manager/secret/" + e(v[1]) + "/versions" + q(v[0]) }},
	"google_dns_managed_zone":        {[]string{"name"}, func(v []string) string { return "/net-services/dns/zones/" + e(v[1]) + "/details" + q(v[0]) }},
	"google_bigquery_dataset": {[]string{"dataset_id"}, func(v []string) string {
		return "/bigquery?project=" + e(v[0]) + "&ws=!1m4!1m3!3m2!1s" + e(v[0]) + "!2s" + e(v[1])
	}},
}

// last takes the final segment of a value that may be a URL (zones are often recorded as one).
func last(s string) string { return s[strings.LastIndex(s, "/")+1:] }

func buildGCP(typ string, attrs any) (Link, bool) {
	r, ok := gcpTable[typ]
	if !ok {
		return Link{}, false
	}
	project := str(attrs, "project")
	if !gcpProjectRe.MatchString(project) {
		return Link{}, false
	}
	v := []string{project}
	for _, k := range r.need {
		s := last(str(attrs, k))
		if k == "location" || k == "region" || k == "zone" {
			// A zonal or regional location; an empty or odd value means no link.
			if !gcpPlaceRe.MatchString(s) {
				return Link{}, false
			}
		} else if !gcpNameRe.MatchString(s) {
			return Link{}, false
		}
		v = append(v, s)
	}
	out := gcpRoot + r.build(v)
	if u, err := url.Parse(out); err != nil || u.Scheme != "https" || u.Host != "console.cloud.google.com" || u.User != nil {
		return Link{}, false
	}
	return Link{URL: out, Cloud: "gcp"}, true
}
