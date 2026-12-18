-- M7-08 / §9.14 PHP 反序列化: the format header (`O:8:"ClassName":1:{`) comes first, a class that
-- gadget chains are built from second. A serialized object alone (a stdClass in a cookie) passes.
local common = require('cdn.waf.common')

local find = string.find

-- Beginnings of namespaces and classes that known gadget chains use (phpggc and the like).
local GADGETS = { 'monolog\\', 'guzzlehttp\\', 'symfony\\component\\', 'illuminate\\', 'laravel\\', 'faker\\generator',
    'doctrine\\', 'zend\\', 'zend_', 'magento\\', 'yii\\', 'think\\', 'phpunit\\', 'swiftmailer', 'slim\\', 'cakephp',
    'kohana', 'codeigniter', 'drupal\\', 'pendingbroadcast', 'fnstream', 'splfileobject', 'soapclient',
    'directoryiterator', 'globiterator', 'ziparchive', 'phardata', 'curlfile', 'pearx', 'pear_', 'dompdf\\',
    'propel', 'rcube_', 'dummyclass', 'wp_', 'vendor\\', 'psr\\', 'league\\', 'mockery\\', 'ratchet\\', 'amphp\\' }

-- class_of returns the first class name of a serialized object in the text, from `from`.
local function object_classes(text)
    local names, from = {}, 1
    while #names < 64 do
        local start, finish, length = find(text, '[OoCc]:(%d+):"', from)
        if not start then break end
        length = tonumber(length)
        if length > 0 and length <= 128 then
            local name = text:sub(finish + 1, finish + length)
            if #name == length and find(text, '^"%s*:%d+:[{"]', finish + length + 1) then
                names[#names + 1] = name
            end
        end
        from = finish + 1
    end
    return names
end

return {
    id = 'php_deserialization',
    attack = 'php_deserialization',
    -- Case matters only for the class list, which is compared lowercase; NUL bytes are part of the format.
    steps = { 'url', 'html', 'escapes' },
    kinds = common.kinds(common.WIDE, { 'binary_head' }),
    check = function(view)
        if #view < 12 then return nil end
        local text = view
        -- A serialized object carried as base64 (cookies): `Tzo...` is `O:`.
        local b64 = find(view, 'Tzo[%w%+/]')
        if b64 and not find(view, 'O:%d+:"') then
            -- The URL step turned `+` into a blank; no blank belongs inside a base64 token.
            text = common.base64((view:sub(b64, b64 + 8191):gsub(' ', '+')), 4096)
        end
        local names = object_classes(text)
        if #names == 0 then return nil end
        for _, name in ipairs(names) do
            local lower = name:lower()
            for _, gadget in ipairs(GADGETS) do
                if find(lower, gadget, 1, true) == 1 then return common.around(text, find(text, name, 1, true) or 1) end
            end
        end
        if find(text:lower(), '__halt_compiler', 1, true) then return common.around(text, 1) end
        return nil
    end,
}
