-- M7-08 / §9.14 Java 代码注入: expression and code injection aimed at Java servers: Log4j lookups
-- (including the ones hidden behind nested lookups), OGNL (Struts), SpEL, the Spring class loader
-- trick and direct calls to the process APIs.
local common = require('cdn.waf.common')

local find, gsub = string.find, string.gsub

local TOKENS = { 'java.lang.runtime', 'java.lang.processbuilder', 'getruntime()', '.getruntime(', 'processbuilder(',
    'scriptenginemanager', 'javax.script.', 'class.forname(', '.getclass().forname', 'class.module.classloader',
    'class.classloader', '#_memberaccess', '_memberaccess[', 'ognlcontext', '@java.lang.', 't(java.lang.',
    'freemarker.template.utility', 'javax.naming.initialcontext', 'new java.lang.', 'java.lang.class',
    'com.opensymphony.xwork2', '#context[', '%{(#', '${(#', '(#_=', '#rt=@' }
local SCHEMES = { 'ldap', 'ldaps', 'rmi', 'dns', 'iiop', 'corba', 'nis', 'nds', 'http', 'https' }

-- unlookup resolves the default and case lookups of Log4j, so `${${::-j}ndi:...}` reads as `${jndi:...}`.
local function unlookup(text)
    for _ = 1, 8 do
        local a, b, c
        text, a = gsub(text, '%${[^{}]-:%-([^{}]*)}', '%1')
        text, b = gsub(text, '%${lower:([^{}]*)}', '%1')
        text, c = gsub(text, '%${upper:([^{}]*)}', '%1')
        if a + b + c == 0 then break end
    end
    return text
end

return {
    id = 'java_code',
    attack = 'java_code_injection',
    steps = { 'url', 'html', 'escapes', 'nul', 'whitespace', 'lower' },
    kinds = common.kinds(common.WIDE, common.NAMES),
    check = function(view)
        if not (find(view, '${', 1, true) or find(view, 'java', 1, true) or find(view, 'class', 1, true)
            or find(view, 'jndi', 1, true) or find(view, '#', 1, true) or find(view, 'processbuilder', 1, true)
            or find(view, 'scriptengine', 1, true) or find(view, 'freemarker', 1, true)) then
            return nil
        end
        local resolved = find(view, '${', 1, true) and unlookup(view) or view
        local at = find(resolved, '${jndi:', 1, true)
        if at then return common.around(resolved, at) end
        local from = 1
        while true do
            local found = find(resolved, 'jndi:', from, true)
            if not found then break end
            for _, scheme in ipairs(SCHEMES) do
                if resolved:sub(found + 5, found + 5 + #scheme + 2) == scheme .. '://' then
                    return common.around(resolved, found)
                end
            end
            from = found + 5
        end
        local token, position = common.first(resolved, TOKENS)
        if token then return common.around(resolved, position) end
        return nil
    end,
}
