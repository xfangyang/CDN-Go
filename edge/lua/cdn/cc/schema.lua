-- M7-02: node-side validation of the `acl` and `cc` sections of a site policy. The Go
-- signer validates every value when the master builds the policy; this check keeps a
-- malformed or hand-edited policy from loading at all, like the other policy sections.
local M = {}

local FIELDS = {
    ip = true, host = true, uri = true, uri_path = true, header = true, method = true, ua = true, referer = true,
    country = true, asn = true, province = true, city = true, isp = true, http_version = true,
    accept_language = true, tls_fingerprint = true,
    -- Count fields are CC-only; the access phase has no counters for ACL.
    unique_ua_count = true, status_404_count = true, unique_tls_fingerprint_count = true,
}
local OPS = {
    eq = true, ne = true, gt = true, contains = true, not_contains = true, prefix = true, suffix = true,
    regex = true, not_regex = true, exists = true, not_exists = true, in_cidr = true, not_in_cidr = true,
}
local FILTER_TYPES = {
    RATE = true, JS = true, SHIELD5 = true, CLICK = true, CLICK_SIMPLE = true, SLIDE = true, SLIDE_SIMPLE = true,
    CAPTCHA = true, ROTATE = true, REDIRECT302 = true, URL_AUTH = true,
}

local function integer(value, low, high)
    return type(value) == 'number' and value % 1 == 0 and value >= low and value <= high
end

local function conditions(list, count_allowed)
    assert(type(list) == 'table' and #list >= 1 and #list <= 20, 'CC_CONDITIONS_INVALID')
    for _, c in ipairs(list) do
        assert(type(c) == 'table' and FIELDS[c.field] and OPS[c.op], 'CC_CONDITION_INVALID')
        local counter = c.field == 'unique_ua_count' or c.field == 'status_404_count'
            or c.field == 'unique_tls_fingerprint_count'
        assert(count_allowed or not counter, 'ACL_COUNT_FIELD')
        assert(c.key == nil or type(c.key) == 'string', 'CC_CONDITION_KEY')
        if c.op ~= 'exists' and c.op ~= 'not_exists' then
            assert(type(c.values) == 'table' and #c.values >= 1 and #c.values <= 100, 'CC_VALUES_INVALID')
            for _, v in ipairs(c.values) do assert(type(v) == 'string' and #v <= 2048, 'CC_VALUE_INVALID') end
        end
    end
end

function M.acl(acl)
    assert(type(acl) == 'table' and (acl.default_action == 'ALLOW' or acl.default_action == 'DENY')
        and type(acl.rules) == 'table' and #acl.rules >= 1 and #acl.rules <= 10000, 'ACL_INVALID')
    for _, rule in ipairs(acl.rules) do
        assert(type(rule) == 'table' and (rule.action == 'ALLOW' or rule.action == 'DENY'), 'ACL_RULE_INVALID')
        conditions(rule.conditions, false)
    end
end

local function filter(f)
    assert(type(f) == 'table' and type(f.id) == 'string' and FILTER_TYPES[f.type] and type(f.params) == 'table',
        'CC_FILTER_INVALID')
    local p = f.params
    assert(integer(p.window_seconds, 1, 3600), 'CC_WINDOW_INVALID')
    assert(p.allowed_failures == nil or integer(p.allowed_failures, 0, 100), 'CC_FAILURES_INVALID')
    for _, name in ipairs({ 'total_threshold', 'url_threshold' }) do
        assert(p[name] == nil or integer(p[name], 0, 1000000000), 'CC_THRESHOLD_INVALID')
    end
    if f.type == 'URL_AUTH' then
        local function param(value) return type(value) == 'string' and value:match('^[%w_]+$') and #value <= 32 end
        assert(p.mode == 'A' or p.mode == 'B', 'URL_AUTH_MODE_INVALID')
        assert(type(p.secret) == 'string' and #p.secret >= 8 and #p.secret <= 128 and not p.secret:find('[%c%s\127-\255]'),
            'URL_AUTH_SECRET_INVALID')
        assert(param(p.sign_param), 'URL_AUTH_PARAM_INVALID')
        if p.mode == 'A' then
            assert(param(p.time_param) and p.time_param ~= p.sign_param, 'URL_AUTH_PARAM_INVALID')
        else
            assert(p.time_param == nil, 'URL_AUTH_PARAM_INVALID')
        end
        assert(integer(p.max_skew_seconds, 1, 2592000), 'URL_AUTH_SKEW_INVALID')
        assert(p.max_uses == nil or integer(p.max_uses, 0, 1000000), 'URL_AUTH_USES_INVALID')
        assert(p.ip_auth == nil or type(p.ip_auth) == 'boolean', 'URL_AUTH_IP_INVALID')
    end
end

-- firewall validates the policy's `firewall` section: the resolved global CC settings. / M7-04
function M.firewall(section)
    assert(type(section) == 'table', 'FIREWALL_INVALID')
    for name in pairs(section) do assert(name == 'cc' or name == 'waf', 'FIREWALL_FIELD_UNKNOWN') end
    -- M7-08: the master switch and the per-request limits of the WAF.
    if section.waf ~= nil then require('cdn.waf.engine').validate_global(section.waf) end
    local cc = section.cc
    if cc == nil then return end
    assert(type(cc) == 'table' and type(cc.enabled) == 'boolean' and integer(cc.ban_seconds, 1, 2592000)
        and integer(cc.whitelist_seconds, 600, 604800) and integer(cc.auto_ipset_threshold, 0, 1000000)
        and integer(cc.tls_handshake_limit, 0, 100000), 'FIREWALL_CC_INVALID')
    assert(cc.block_mode == 'PAGE' or cc.block_mode == 'DROP' or cc.block_mode == 'IPSET', 'FIREWALL_BLOCK_MODE_INVALID')
    for _, name in ipairs({ 'whitelist', 'blacklist' }) do
        assert(type(cc[name]) == 'table' and #cc[name] <= 10000, 'FIREWALL_LIST_INVALID')
        for _, entry in ipairs(cc[name]) do assert(type(entry) == 'string' and #entry <= 64, 'FIREWALL_LIST_INVALID') end
        -- Compiling checks every entry parses; the result is kept by cdn.cc.firewall.
        require('cdn.cc.iplist').compile(cc[name])
    end
end

-- group validates a rule group: the site's own, or the one it switches to.
local function group(g)
    assert(type(g) == 'table' and type(g.rules) == 'table' and #g.rules <= 10000, 'CC_GROUP_INVALID')
    for _, rule in ipairs(g.rules) do
        assert(type(rule) == 'table' and type(rule.id) == 'string' and (rule.action == 'BLOCK' or rule.action == 'LOG')
            and (rule.match_mode == 'STOP' or rule.match_mode == 'CONTINUE') and type(rule.matcher) == 'table',
            'CC_RULE_INVALID')
        conditions(rule.matcher.conditions, true)
        filter(rule.filter1)
        if rule.filter2 ~= nil then
            filter(rule.filter2)
            assert(rule.filter2.id ~= rule.filter1.id, 'CC_FILTERS_SAME')
        end
    end
end

function M.cc(cc)
    assert(type(cc) == 'table' and type(cc.key) == 'string' and #cc.key >= 32 and type(cc.digest) == 'string'
        and cc.digest ~= '' and (cc.whitelist_seconds == nil or cc.whitelist_seconds == 0
            or integer(cc.whitelist_seconds, 600, 604800)), 'CC_INVALID')
    assert(cc.block_mode == nil or cc.block_mode == 'PAGE' or cc.block_mode == 'DROP', 'CC_BLOCK_MODE_INVALID')
    assert(cc.ban_seconds == nil or integer(cc.ban_seconds, 1, 2592000), 'CC_BAN_SECONDS_INVALID')
    assert(cc.crawler == nil or cc.crawler == 'ALLOW' or cc.crawler == 'BLOCK', 'CC_CRAWLER_INVALID')
    for _, name in ipairs({ 'whitelist', 'blacklist' }) do
        local list = cc[name]
        assert(list == nil or (type(list) == 'table' and #list <= 1000), 'CC_LIST_INVALID')
        -- Compiling checks that every entry parses.
        require('cdn.cc.iplist').compile(list)
    end
    assert(cc.exceptions == nil or (type(cc.exceptions) == 'table' and #cc.exceptions <= 100), 'CC_EXCEPTIONS_INVALID')
    for _, rule in ipairs(cc.exceptions or {}) do
        assert(type(rule) == 'table' and type(rule.id) == 'string' and (rule.action == 'ALLOW' or rule.action == 'BLOCK'),
            'CC_EXCEPTION_INVALID')
        conditions(rule.conditions, true)
    end
    if cc.switch ~= nil then
        assert(type(cc.switch) == 'table' and integer(cc.switch.qps, 1, 1000000), 'CC_SWITCH_INVALID')
        group(cc.switch.group)
    end
    assert(cc.cookie_domain == nil or type(cc.cookie_domain) == 'string', 'CC_DOMAIN_INVALID')
    group(cc.group)
end

-- site validates the optional sections of one site.
function M.site(site)
    if site.acl ~= nil then M.acl(site.acl) end
    if site.cc ~= nil then M.cc(site.cc) end
    -- M7-08: the site's WAF switch and the mode of every built-in module.
    if site.waf ~= nil then require('cdn.waf.engine').validate(site.waf) end
end

return M
