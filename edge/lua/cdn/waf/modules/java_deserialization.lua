-- M7-08 / §9.14 Java 反序列化: the format header comes first, a dangerous class name second. A
-- serialized Java stream (raw, hex or base64) is not an attack by itself (sessions are serialized);
-- one that names a gadget class is. The same two steps apply to the JSON type marker that Fastjson
-- and Jackson read and to the XML that XMLDecoder runs.
local common = require('cdn.waf.common')

local find = string.find

-- Classes the known gadget chains are built from (commons-collections, TemplatesImpl, Spring ...).
local GADGETS = { 'org.apache.commons.collections', 'invokertransformer', 'chainedtransformer', 'constanttransformer',
    'instantiatetransformer', 'templatesimpl', 'beancomparator', 'annotationinvocationhandler', 'jdbcrowsetimpl',
    'badattributevalueexpexception', 'org.springframework.beans.factory', 'ysoserial', 'com.sun.org.apache.xalan',
    'java.lang.runtime', 'java.lang.processbuilder', 'javax.script', 'org.codehaus.groovy.runtime',
    'com.mchange.v2.c3p0', 'org.apache.xbean', 'jdkdynamicaopproxy', 'objectfactorydelegatinginvocationhandler',
    'org.mozilla.javascript', 'org.apache.wicket', 'lazymap', 'tiedmapentry', 'org.hibernate.engine.spi',
    'com.sun.rowset', 'java.beans.xmldecoder', 'org.apache.myfaces', 'com.sun.syndication.feed.impl' }
-- Classes Fastjson and Jackson are made to instantiate by a `@type` member.
local TYPES = { 'com.mchange.v2.c3p0', 'com.sun.rowset.jdbcrowsetimpl', 'java.lang.class', 'java.lang.autocloseable', 'com.sun.org.apache.bcel',
    'org.apache.ibatis.datasource', 'com.mysql.jdbc', 'org.apache.tomcat.dbcp', 'org.apache.commons.dbcp',
    'com.zaxxer.hikari', 'javax.naming', 'ch.qos.logback', 'org.apache.xbean.propertyeditor.jndiconverter',
    'org.apache.shiro.jndi', 'java.lang.runtime', 'java.lang.processbuilder', 'templatesimpl',
    'org.springframework.beans.factory', 'org.apache.commons.collections', 'com.sun.org.apache.xalan',
    'java.net.inetaddress', 'java.net.url', 'java.io.fileoutputstream', 'java.io.fileinputstream' }

return {
    id = 'java_deserialization',
    attack = 'java_deserialization',
    -- No lowercasing and no NUL removal: the header holds NUL bytes and base64 is case sensitive.
    steps = { 'url', 'html', 'escapes' },
    kinds = common.kinds(common.WIDE, { 'binary_head' }),
    check = function(view, item)
        if #view < 8 then return nil end
        local lower = view:lower()
        -- A JSON member `"@type": "<class>"` is parsed apart from its value: the value is the class.
        if item.name == '@type' or item.name == '@class' then
            local class = common.first(lower, TYPES)
            if class then return common.around(view, 1) end
        end
        -- XMLDecoder: `<java ...><object class="java.lang.ProcessBuilder">`.
        if find(lower, '<java', 1, true) and find(lower, '<object', 1, true) then
            local class, at = common.first(lower, { 'java.lang.processbuilder', 'java.lang.runtime',
                'javax.script', 'java.io.fileoutputstream', 'java.net.url' })
            if class then return common.around(view, at) end
        end
        -- Fastjson / Jackson: a type marker, then one of the classes known to be abused.
        local marker = find(lower, '"@type"', 1, true) or find(lower, "'@type'", 1, true)
        if marker then
            local window = lower:sub(marker, marker + 400)
            local class, at = common.first(window, TYPES)
            if class then return common.around(view, marker + at - 1) end
        end
        -- Serialized stream: raw bytes, hex or base64 header.
        local raw = find(view, '\172\237\0\5', 1, true)
        if raw then
            local class, at = common.first(lower, GADGETS)
            if class then return common.around(view, at) end
            return nil
        end
        local hex = find(lower, 'aced0005', 1, true)
        if hex then
            -- Class names in a hex dump are hex themselves: decode the dump.
            local bytes = view:sub(hex, hex + 4096):gsub('%x%x', function(pair) return string.char(tonumber(pair, 16)) end)
            local class, at = common.first(bytes:lower(), GADGETS)
            if class then return common.around(view, hex + (at - 1) * 2) end
            return nil
        end
        local b64 = find(view, 'rO0AB', 1, true)
        if b64 then
            -- The URL step turned `+` into a blank; no blank belongs inside a base64 token.
            local decoded = common.base64((view:sub(b64, b64 + 349525):gsub(' ', '+')), 262144)
            local class = common.first(decoded:lower(), GADGETS)
            if class then return common.around(view, b64) end
        end
        return nil
    end,
}
