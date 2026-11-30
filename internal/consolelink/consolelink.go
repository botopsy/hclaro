// Package consolelink builds "Open in cloud console" links (AWS, Google Cloud, Azure) from
// redacted resource attributes.
// It reads nothing and runs nothing; values are percent-encoded and the host is only ever
// built from a validated partition and region.
package consolelink

import (
	"net/url"
	"regexp"
	"strings"
)

// redacted is what state redaction leaves in place of a hidden value (state.Redacted).
const redacted = "[redacted]"

// Link is a finished console URL. Generic marks the ARN-only fallback.
type Link struct {
	URL string `json:"url"`
	// Cloud is "aws", "gcp" or "azure"; the UI words the link from it.
	Cloud   string `json:"cloud"`
	Generic bool   `json:"generic,omitempty"`
}

// Build returns the console link for a resource of a supported provider, or false. attrs are
// the already redacted attributes: a hidden, missing or non-string value yields no link.
// tenant is the Azure tenant ID of the execution profile the object was read or planned under, or ""
// for the portal default; it is used only for Azure links.
func Build(provider, typ string, attrs any, tenant string) (Link, bool) {
	switch {
	case strings.HasSuffix(provider, "/aws"):
		return buildAWS(typ, attrs)
	case strings.HasSuffix(provider, "/google"), strings.HasSuffix(provider, "/google-beta"):
		return buildGCP(typ, attrs)
	case strings.HasSuffix(provider, "/azurerm"):
		return buildAzure(typ, attrs, tenant)
	}
	return Link{}, false
}

// str reads one plain string attribute; hidden, oversized or control-character values read as empty.
func str(attrs any, key string) string {
	m, _ := attrs.(map[string]any)
	s, _ := m[key].(string)
	if s == redacted || len(s) > 2048 || strings.ContainsAny(s, "\x00\r\n") {
		return ""
	}
	return s
}

var (
	regionRe = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-[0-9]$`)
	// The first ARN fields: arn:partition:service:region:account:resource.
	arnRe = regexp.MustCompile(`^arn:(aws|aws-cn|aws-us-gov):[a-z0-9-]+:([a-z0-9-]*):([0-9]*):(.+)$`)
)

// A row builds one type's URL from the partition console root or regional host.
// shortcut: AWS only and a fixed table; add Google Cloud and Azure as their own tables later.
type row struct {
	global bool // no region needed (IAM, Route 53, CloudFront)
	build  func(c ctx) string
}

type ctx struct {
	root, host, region, account string // root: global console URL; host: regional console URL
	attr                        func(string) string
}

func e(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

var table = map[string]row{
	"aws_instance": {false, func(c ctx) string {
		return c.host + "/ec2/home?region=" + e(c.region) + "#InstanceDetails:instanceId=" + e(c.attr("id"))
	}},
	"aws_s3_bucket": {false, func(c ctx) string { return c.root + "/s3/buckets/" + e(c.attr("bucket")) + "?region=" + e(c.region) }},
	"aws_db_instance": {false, func(c ctx) string {
		return c.host + "/rds/home?region=" + e(c.region) + "#database:id=" + e(c.attr("identifier")) + ";is-cluster=false"
	}},
	"aws_lambda_function": {false, func(c ctx) string {
		return c.host + "/lambda/home?region=" + e(c.region) + "#/functions/" + e(c.attr("function_name"))
	}},
	"aws_iam_role": {true, func(c ctx) string { return c.root + "/iam/home#/roles/details/" + e(c.attr("name")) }},
	"aws_vpc": {false, func(c ctx) string {
		return c.host + "/vpcconsole/home?region=" + e(c.region) + "#VpcDetails:VpcId=" + e(c.attr("id"))
	}},
	"aws_subnet": {false, func(c ctx) string {
		return c.host + "/vpcconsole/home?region=" + e(c.region) + "#SubnetDetails:subnetId=" + e(c.attr("id"))
	}},
	"aws_security_group": {false, func(c ctx) string {
		return c.host + "/vpcconsole/home?region=" + e(c.region) + "#SecurityGroup:securityGroupId=" + e(c.attr("id"))
	}},
	"aws_lb": {false, func(c ctx) string {
		return c.host + "/ec2/home?region=" + e(c.region) + "#LoadBalancer:loadBalancerArn=" + e(c.attr("arn"))
	}},
	"aws_eks_cluster": {false, func(c ctx) string {
		return c.host + "/eks/home?region=" + e(c.region) + "#/clusters/" + e(c.attr("name"))
	}},
	"aws_ecs_cluster": {false, func(c ctx) string {
		return c.host + "/ecs/v2/clusters/" + e(c.attr("name")) + "/services?region=" + e(c.region)
	}},
	"aws_ecr_repository": {false, func(c ctx) string {
		return c.host + "/ecr/repositories/private/" + e(c.account) + "/" + e(c.attr("name")) + "?region=" + e(c.region)
	}},
	"aws_dynamodb_table": {false, func(c ctx) string {
		return c.host + "/dynamodbv2/home?region=" + e(c.region) + "#table?name=" + e(c.attr("name"))
	}},
	"aws_sqs_queue": {false, func(c ctx) string {
		return c.host + "/sqs/v3/home?region=" + e(c.region) + "#/queues/" + e(c.attr("url"))
	}},
	"aws_sns_topic": {false, func(c ctx) string {
		return c.host + "/sns/v3/home?region=" + e(c.region) + "#/topic/" + e(c.attr("arn"))
	}},
	"aws_cloudwatch_log_group": {false, func(c ctx) string {
		return c.host + "/cloudwatch/home?region=" + e(c.region) + "#logsV2:log-groups/log-group/" + strings.ReplaceAll(e(c.attr("name")), "%2F", "$252F")
	}},
	"aws_route53_zone":            {true, func(c ctx) string { return c.root + "/route53/v2/hostedzones#ListRecordSets/" + e(c.attr("zone_id")) }},
	"aws_cloudfront_distribution": {true, func(c ctx) string { return c.root + "/cloudfront/v4/home#/distributions/" + e(c.attr("id")) }},
	"aws_kms_key": {false, func(c ctx) string {
		return c.host + "/kms/home?region=" + e(c.region) + "#/kms/keys/" + e(c.attr("key_id"))
	}},
	"aws_secretsmanager_secret": {false, func(c ctx) string {
		return c.host + "/secretsmanager/secret?name=" + e(c.attr("name")) + "&region=" + e(c.region)
	}},
	"aws_ssm_parameter": {false, func(c ctx) string {
		return c.host + "/systems-manager/parameters/" + e(strings.TrimPrefix(c.attr("name"), "/")) + "/description?region=" + e(c.region)
	}},
}

func buildAWS(typ string, attrs any) (Link, bool) {
	if !strings.HasPrefix(typ, "aws_") {
		return Link{}, false
	}
	attr := func(k string) string { return str(attrs, k) }
	partition, region, account := "aws", attr("region"), ""
	if g := arnRe.FindStringSubmatch(attr("arn")); g != nil {
		partition, account = g[1], g[3]
		if g[2] != "" {
			region = g[2]
		}
	} else {
		switch {
		case strings.HasPrefix(region, "us-gov-"):
			partition = "aws-us-gov"
		case strings.HasPrefix(region, "cn-"):
			partition = "aws-cn"
		}
	}
	domain := map[string]string{"aws": "aws.amazon.com", "aws-cn": "amazonaws.cn", "aws-us-gov": "amazonaws-us-gov.com"}[partition]
	c := ctx{root: "https://console." + domain, region: region, account: account, attr: attr}
	r, known := table[typ]
	if known && !r.global && !regionRe.MatchString(region) {
		return Link{}, false
	}
	if known {
		c.host = "https://" + region + ".console." + domain
		if r.global {
			c.host = c.root
		}
		if account == "" && typ == "aws_ecr_repository" {
			return Link{}, false
		}
		out := r.build(c)
		if !emptyValue(typ, c) && safe(out, domain) {
			return Link{URL: out, Cloud: "aws"}, true
		}
		return Link{}, false
	}
	// Generic ARN link for any other AWS type that has an arn.
	if arn := attr("arn"); arnRe.MatchString(arn) {
		if out := "https://console." + domain + "/go/view?arn=" + e(arn); safe(out, domain) {
			return Link{URL: out, Cloud: "aws", Generic: true}, true
		}
	}
	return Link{}, false
}

// emptyValue reports a row whose required attribute was missing or hidden, which would
// otherwise leave an empty path segment in the URL.
func emptyValue(typ string, c ctx) bool {
	need := map[string]string{
		"aws_instance": "id", "aws_s3_bucket": "bucket", "aws_db_instance": "identifier", "aws_lambda_function": "function_name",
		"aws_iam_role": "name", "aws_vpc": "id", "aws_subnet": "id", "aws_security_group": "id", "aws_lb": "arn", "aws_eks_cluster": "name",
		"aws_ecs_cluster": "name", "aws_ecr_repository": "name", "aws_dynamodb_table": "name", "aws_sqs_queue": "url", "aws_sns_topic": "arn",
		"aws_cloudwatch_log_group": "name", "aws_route53_zone": "zone_id", "aws_cloudfront_distribution": "id", "aws_kms_key": "key_id",
		"aws_secretsmanager_secret": "name", "aws_ssm_parameter": "name",
	}
	return c.attr(need[typ]) == ""
}

// safe re-parses the finished URL: https, no userinfo, and a host that is the partition's
// console domain or one of its subdomains.
func safe(raw, domain string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	h := u.Hostname()
	return h == "console."+domain || (strings.HasSuffix(h, ".console."+domain) && !strings.Contains(strings.TrimSuffix(h, ".console."+domain), "."))
}
