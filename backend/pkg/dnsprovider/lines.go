package dnsprovider

import (
	"sort"
	"strings"
)

var provinces = map[string]string{
	"北京": "BEIJING", "天津": "TIANJIN", "河北": "HEBEI", "山西": "SHANXI", "内蒙古": "NEIMENGGU",
	"辽宁": "LIAONING", "吉林": "JILIN", "黑龙江": "HEILONGJIANG", "上海": "SHANGHAI", "江苏": "JIANGSU",
	"浙江": "ZHEJIANG", "安徽": "ANHUI", "福建": "FUJIAN", "江西": "JIANGXI", "山东": "SHANDONG",
	"河南": "HENAN", "湖北": "HUBEI", "湖南": "HUNAN", "广东": "GUANGDONG", "广西": "GUANGXI",
	"海南": "HAINAN", "重庆": "CHONGQING", "四川": "SICHUAN", "贵州": "GUIZHOU", "云南": "YUNNAN",
	"西藏": "XIZANG", "陕西": "SHAANXI", "甘肃": "GANSU", "青海": "QINGHAI", "宁夏": "NINGXIA", "新疆": "XINJIANG",
}

func mappedLine(provider, id, name string) string {
	switch provider {
	case "aliyun":
		if code := map[string]string{"default": "DEFAULT", "internal": "CN", "oversea": "OVERSEAS", "telecom": "CN_TELECOM", "unicom": "CN_UNICOM", "mobile": "CN_MOBILE", "edu": "CN_EDU"}[id]; code != "" {
			return code
		}
		if strings.HasPrefix(id, "cn_region_") {
			p := strings.ToUpper(strings.TrimPrefix(id, "cn_region_"))
			if p == "SHANNXI" {
				p = "SHAANXI"
			} // Aliyun's published geographic code.
			for _, v := range provinces {
				if p == v {
					return "CN_" + p
				}
			}
		}
	case "huaweicloud":
		if code := map[string]string{"default_view": "DEFAULT", "CN": "CN", "Abroad": "OVERSEAS", "Dianxin": "CN_TELECOM", "Liantong": "CN_UNICOM", "Yidong": "CN_MOBILE", "Jiaoyuwang": "CN_EDU"}[id]; code != "" {
			return code
		}
		// Bare province IDs are geographic lines; Dianxin_Beijing is not CN_BEIJING.
		for _, p := range provinces {
			if strings.EqualFold(id, p) {
				return "CN_" + p
			}
		}
	case "dnspod", "dnspod_intl":
		if id == "0" || id == "default" {
			return "DEFAULT"
		}
		if c := map[string]string{"默认": "DEFAULT", "Default": "DEFAULT", "境内": "CN", "境外": "OVERSEAS", "电信": "CN_TELECOM", "联通": "CN_UNICOM", "移动": "CN_MOBILE", "教育网": "CN_EDU", "中国大陆": "CN", "中国大陆以外": "OVERSEAS", "China Telecom": "CN_TELECOM", "China Unicom": "CN_UNICOM", "China Mobile": "CN_MOBILE", "CERNET": "CN_EDU", "Chinese mainland": "CN", "Outside Chinese mainland": "OVERSEAS"}[name]; c != "" {
			return c
		}
		if p := provinces[name]; p != "" {
			return "CN_" + p
		}
	case "cloudflare":
		if id == "default" {
			return "DEFAULT"
		}
	case "dns51":
		// Fixed base-line IDs from the vendor's published table (M7-12).
		return map[string]string{"0": "DEFAULT", "285344768": "CN_TELECOM", "285345792": "CN_UNICOM", "285346816": "CN_MOBILE", "285347840": "CN_EDU", "285343744": "CN"}[id]
	case "dnsla":
		if id == "default" {
			return "DEFAULT"
		}
		// The adapter only passes level-1 operator/region nodes and provinces under the mainland branch.
		if c := chineseLine(name); c != "" && c != "DEFAULT" {
			return c
		}
		if p := provinces[name]; p != "" {
			return "CN_" + p
		}
	case "jdcloud", "dnscom":
		// Top-level labels only; province labels are ambiguous below an operator.
		return chineseLine(name)
	}
	return ""
}

func normalizeLines(provider string, rows []Line) ([]Line, error) {
	seen := map[string]string{}
	out := make([]Line, 0, len(rows))
	for _, l := range rows {
		l.Code = mappedLine(provider, l.ProviderID, l.Name)
		if l.Code == "" {
			continue
		}
		if prior, exists := seen[l.Code]; exists {
			if prior != l.ProviderID {
				return nil, failure(provider, "Lines", Protocol, "AMBIGUOUS_LINE")
			}
			continue
		}
		if l.ProviderID == "" {
			return nil, failure(provider, "Lines", Protocol, "LINE_ID")
		}
		seen[l.Code], out = l.ProviderID, append(out, l)
	}
	if seen["DEFAULT"] == "" {
		return nil, failure(provider, "Lines", Precondition, "LINES_UNVERIFIED")
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out, nil
}
