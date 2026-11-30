package consolelink

import (
	"net/url"
	"strings"
	"testing"
)

const aws = "registry.terraform.io/hashicorp/aws"

func TestBuild(t *testing.T) {
	arn := func(svc, res string) string { return "arn:aws:" + svc + ":eu-west-1:123456789012:" + res }
	cases := []struct {
		typ   string
		attrs map[string]any
		want  string
	}{
		{"aws_instance", map[string]any{"id": "i-0abc", "arn": arn("ec2", "instance/i-0abc")}, "https://eu-west-1.console.aws.amazon.com/ec2/home?region=eu-west-1#InstanceDetails:instanceId=i-0abc"},
		{"aws_s3_bucket", map[string]any{"bucket": "my bucket", "region": "eu-west-1"}, "https://console.aws.amazon.com/s3/buckets/my%20bucket?region=eu-west-1"},
		{"aws_iam_role", map[string]any{"name": "app/role", "arn": "arn:aws:iam::123456789012:role/app"}, "https://console.aws.amazon.com/iam/home#/roles/details/app%2Frole"},
		{"aws_cloudwatch_log_group", map[string]any{"name": "/aws/lambda/x", "arn": arn("logs", "log-group:/aws/lambda/x")}, "https://eu-west-1.console.aws.amazon.com/cloudwatch/home?region=eu-west-1#logsV2:log-groups/log-group/$252Faws$252Flambda$252Fx"},
		{"aws_ecr_repository", map[string]any{"name": "web", "arn": arn("ecr", "repository/web")}, "https://eu-west-1.console.aws.amazon.com/ecr/repositories/private/123456789012/web?region=eu-west-1"},
		{"aws_vpc", map[string]any{"id": "vpc-1", "arn": "arn:aws-us-gov:ec2:us-gov-west-1:123456789012:vpc/vpc-1"}, "https://us-gov-west-1.console.amazonaws-us-gov.com/vpcconsole/home?region=us-gov-west-1#VpcDetails:VpcId=vpc-1"},
		{"aws_subnet", map[string]any{"id": "subnet-1", "arn": "arn:aws-cn:ec2:cn-north-1:123456789012:subnet/subnet-1"}, "https://cn-north-1.console.amazonaws.cn/vpcconsole/home?region=cn-north-1#SubnetDetails:subnetId=subnet-1"},
		{"aws_cloudfront_distribution", map[string]any{"id": "E1ABC"}, "https://console.aws.amazon.com/cloudfront/v4/home#/distributions/E1ABC"},
		{"aws_kms_alias", map[string]any{"arn": arn("kms", "alias/x")}, "https://console.aws.amazon.com/go/view?arn=arn%3Aaws%3Akms%3Aeu-west-1%3A123456789012%3Aalias%2Fx"},
	}
	for _, c := range cases {
		got, ok := Build(aws, c.typ, c.attrs, "")
		if !ok || got.URL != c.want {
			t.Errorf("%s: got %q ok=%v, want %q", c.typ, got.URL, ok, c.want)
		}
		if got.Generic != (c.typ == "aws_kms_alias") {
			t.Errorf("%s: generic=%v", c.typ, got.Generic)
		}
	}
}

func TestBuildNoLink(t *testing.T) {
	hidden := map[string]any{"id": "[redacted]", "arn": "[redacted]", "region": "eu-west-1"}
	for name, c := range map[string]struct {
		provider, typ string
		attrs         any
	}{
		"redacted id and arn": {aws, "aws_instance", hidden},
		"no region":           {aws, "aws_instance", map[string]any{"id": "i-1"}},
		"bad region":          {aws, "aws_instance", map[string]any{"id": "i-1", "region": "evil.com/#"}},
		"other provider":      {"registry.terraform.io/hashicorp/google", "aws_instance", map[string]any{"id": "i-1", "region": "eu-west-1"}},
		"not a map":           {aws, "aws_instance", nil},
	} {
		if got, ok := Build(c.provider, c.typ, c.attrs, ""); ok {
			t.Errorf("%s: got link %q", name, got.URL)
		}
	}
}

func FuzzBuildHost(f *testing.F) {
	f.Add("i-1\x00", "eu-west-1")
	f.Add("a/../?#@evil.com", "us-gov-west-1")
	f.Add("%2e%2e\\\\", "cn-north-1")
	f.Fuzz(func(t *testing.T, id, region string) {
		for typ := range table {
			attrs := map[string]any{"id": id, "bucket": id, "name": id, "identifier": id, "function_name": id, "zone_id": id, "key_id": id, "url": id, "region": region, "arn": "arn:aws:ec2:" + region + ":123456789012:" + id}
			got, ok := Build(aws, typ, attrs, "")
			if !ok {
				continue
			}
			u, err := url.Parse(got.URL)
			h := ""
			if err == nil {
				h = u.Hostname()
			}
			if err != nil || u.Scheme != "https" || u.User != nil || !(strings.HasSuffix(h, "console.aws.amazon.com") || strings.HasSuffix(h, "console.amazonaws.cn") || strings.HasSuffix(h, "console.amazonaws-us-gov.com")) {
				t.Fatalf("%s: unsafe link %q", typ, got.URL)
			}
		}
	})
}

const (
	google  = "registry.terraform.io/hashicorp/google"
	azurerm = "registry.terraform.io/hashicorp/azurerm"
	armID   = "/subscriptions/00000000-1111-2222-3333-444444444444/resourceGroups/rg-app/providers/Microsoft.Storage/storageAccounts/stapp"
)

func TestBuildGCPAndAzure(t *testing.T) {
	for _, c := range []struct {
		provider, typ string
		attrs         map[string]any
		want, cloud   string
	}{
		{google, "google_compute_instance", map[string]any{"project": "my-proj-1", "name": "vm-1", "zone": "https://www.googleapis.com/compute/v1/projects/my-proj-1/zones/europe-west1-b"}, "https://console.cloud.google.com/compute/instancesDetail/zones/europe-west1-b/instances/vm-1?project=my-proj-1", "gcp"},
		{google, "google_storage_bucket", map[string]any{"project": "my-proj-1", "name": "my-bucket"}, "https://console.cloud.google.com/storage/browser/my-bucket?project=my-proj-1", "gcp"},
		{"registry.terraform.io/hashicorp/google-beta", "google_container_cluster", map[string]any{"project": "my-proj-1", "name": "gke", "location": "europe-west1"}, "https://console.cloud.google.com/kubernetes/clusters/details/europe-west1/gke/details?project=my-proj-1", "gcp"},
		{azurerm, "azurerm_storage_account", map[string]any{"id": armID}, "https://portal.azure.com/#@/resource" + armID, "azure"},
		{azurerm, "azurerm_resource_group", map[string]any{"id": "/subscriptions/00000000-1111-2222-3333-444444444444/resourceGroups/rg (1)"}, "https://portal.azure.com/#@/resource/subscriptions/00000000-1111-2222-3333-444444444444/resourceGroups/rg%20%281%29", "azure"},
	} {
		got, ok := Build(c.provider, c.typ, c.attrs, "")
		if !ok || got.URL != c.want || got.Cloud != c.cloud {
			t.Errorf("%s: got %+v ok=%v, want %q", c.typ, got, ok, c.want)
		}
	}
	for name, c := range map[string]struct {
		provider, typ string
		attrs         map[string]any
	}{
		"gcp redacted name":    {google, "google_storage_bucket", map[string]any{"project": "my-proj-1", "name": "[redacted]"}},
		"gcp no project":       {google, "google_storage_bucket", map[string]any{"name": "b"}},
		"gcp bad project":      {google, "google_storage_bucket", map[string]any{"project": "x/../evil", "name": "b"}},
		"gcp bad zone":         {google, "google_compute_instance", map[string]any{"project": "my-proj-1", "name": "vm", "zone": "../"}},
		"gcp type not in list": {google, "google_kms_key_ring", map[string]any{"project": "my-proj-1", "name": "k"}},
		"azure redacted id":    {azurerm, "azurerm_storage_account", map[string]any{"id": "[redacted]"}},
		"azure not an ARM id":  {azurerm, "azurerm_storage_account", map[string]any{"id": "stapp"}},
		"azure injected id":    {azurerm, "azurerm_storage_account", map[string]any{"id": armID + "?x=1#y"}},
		"azure other type":     {azurerm, "aws_instance", map[string]any{"id": armID}},
	} {
		if got, ok := Build(c.provider, c.typ, c.attrs, ""); ok {
			t.Errorf("%s: got link %q", name, got.URL)
		}
	}
}

func FuzzBuildOtherClouds(f *testing.F) {
	f.Add("a/../?#@evil.com", "europe-west1")
	f.Add("/subscriptions/00000000-1111-2222-3333-444444444444/x?#", "us-central1-a")
	f.Fuzz(func(t *testing.T, v, place string) {
		attrs := map[string]any{"project": "my-proj-1", "id": v, "name": v, "zone": place, "region": place, "location": place, "email": v, "secret_id": v, "dataset_id": v}
		for _, c := range []struct{ provider, typ, host string }{{google, "", "console.cloud.google.com"}, {azurerm, "azurerm_x", "portal.azure.com"}} {
			types := []string{c.typ}
			if c.typ == "" {
				types = nil
				for typ := range gcpTable {
					types = append(types, typ)
				}
			}
			for _, typ := range types {
				got, ok := Build(c.provider, typ, attrs, v)
				if !ok {
					continue
				}
				u, err := url.Parse(got.URL)
				if err != nil || u.Scheme != "https" || u.Host != c.host || u.User != nil {
					t.Fatalf("%s: unsafe link %q", typ, got.URL)
				}
			}
		}
	})
}

func TestAzureTenant(t *testing.T) {
	attrs := map[string]any{"id": armID}
	const tenant = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	for _, c := range []struct{ tenant, prefix string }{
		{tenant, "https://portal.azure.com/#@" + tenant + "/resource/subscriptions/"},
		{"", "https://portal.azure.com/#@/resource/subscriptions/"},
		{"contoso.com/../x", "https://portal.azure.com/#@/resource/subscriptions/"}, // not a GUID: default
	} {
		if got, ok := Build(azurerm, "azurerm_storage_account", attrs, c.tenant); !ok || !strings.HasPrefix(got.URL, c.prefix) {
			t.Errorf("tenant %q: got %q", c.tenant, got.URL)
		}
	}
}
