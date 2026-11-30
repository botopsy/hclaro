package consolelink

import (
	"net/url"
	"regexp"
	"strings"
)

// An ARM resource ID: /subscriptions/<guid>/resourceGroups/<rg>/... Every azurerm resource
// records its ID this way, so one portal link covers every type.
var armIDRe = regexp.MustCompile(`^/subscriptions/[0-9A-Fa-f]{8}(-[0-9A-Fa-f]{4}){3}-[0-9A-Fa-f]{12}(/[A-Za-z0-9._()~ -]+)+$`)

var tenantRe = regexp.MustCompile(`^[0-9A-Fa-f]{8}(-[0-9A-Fa-f]{4}){3}-[0-9A-Fa-f]{12}$`)

func buildAzure(typ string, attrs any, tenant string) (Link, bool) {
	id := str(attrs, "id")
	if !strings.HasPrefix(typ, "azurerm_") || !armIDRe.MatchString(id) {
		return Link{}, false
	}
	parts := strings.Split(id[1:], "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	// A profile that names a tenant opens the resource in it; otherwise (or if the value is not a GUID) the portal default.
	if !tenantRe.MatchString(tenant) {
		tenant = ""
	}
	// shortcut: the public portal only; sovereign clouds (portal.azure.us, .cn) are not detectable from state.
	return Link{URL: "https://portal.azure.com/#@" + tenant + "/resource/" + strings.Join(parts, "/"), Cloud: "azure"}, true
}
