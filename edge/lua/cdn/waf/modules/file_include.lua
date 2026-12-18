-- M7-08 / §9.14 文件包含: a value that makes the application read or run a file it should not.
-- Directory traversal, well-known system files, the stream wrappers of PHP and a remote file in a
-- parameter that names a file to include.
local common = require('cdn.waf.common')

local find = string.find

-- System files an attacker asks for. A hit needs a path form, so a word in prose is not one.
local SENSITIVE = { '/etc/passwd', '/etc/shadow', '/etc/group', '/etc/sudoers', '/etc/ssh/', '/etc/issue',
    '/proc/self/', '/proc/version', '/proc/net/', '/proc/cpuinfo', '/root/.ssh', '.ssh/id_rsa', '/var/log/',
    '/var/lib/php/sess', 'boot.ini', 'win.ini', 'windows/system32', 'windows/system.ini', 'winnt/',
    'web-inf/web.xml', 'meta-inf/', '.htpasswd', 'wp-config.php', 'web.config', 'c:/windows', 'c:/boot' }
local WRAPPERS = { php = true, phar = true, zip = true, data = true, expect = true, glob = true, file = true,
    ['compress.zlib'] = true, ['compress.bzip2'] = true, ssh2 = true, rar = true, ogg = true }
-- Names of parameters that carry a file to include; a remote URL there is a remote file inclusion.
local INCLUDE_NAMES = { file = true, page = true, inc = true, include = true, path = true, template = true,
    tpl = true, lang = true, module = true, view = true, doc = true, document = true, folder = true,
    root = true, dir = true, pg = true, style = true, pdf = true, load = true, content = true, layout = true }
local SCRIPT_END = { '.php', '.txt', '.inc', '.jsp', '.asp', '.aspx', '.phtml', '.pl', '.py', '.sh' }

local function count(text, needle)
    local n, at = 0, 1
    while true do
        local found = find(text, needle, at, true)
        if not found then return n end
        n, at = n + 1, found + #needle
    end
end

return {
    id = 'file_include',
    attack = 'file_inclusion',
    steps = { 'url', 'html', 'escapes', 'nul', 'lower' },
    kinds = common.kinds(common.VALUES, { 'path' }),
    check = function(view, item)
        -- Overlong UTF-8 (`%c0%af`) is how old servers were made to read `/` and `.`.
        local text = view:gsub('\192\175', '/'):gsub('\192\174', '.'):gsub('\224\128\175', '/'):gsub('\\', '/')
        -- `....//`, `.../` and `..;/` are what a filter that removes `../` once leaves behind.
        local flat = text:gsub('%.%.;/', '../'):gsub('%.%.%.+/+', '../'):gsub('%.%./+', '../')
        local up = count(flat, '../')
        if flat:sub(-3) == '/..' then up = up + 1 end
        if item.kind == 'path' then
            -- A client never sends `..` in a path: browsers resolve it before they ask.
            if up >= 1 then return common.around(flat, find(flat, '..', 1, true) or 1) end
            return nil
        end
        if up >= 2 then return common.around(flat, find(flat, '../', 1, true) or 1) end
        local needle, at = common.first(text, SENSITIVE)
        if needle then return common.around(text, at) end
        local scheme = text:match('^%s*([%a][%w%.%+%-]*):')
        -- `data:` is a file only when it carries text or code; an image in a data URI is an image.
        local data_text = scheme == 'data' and (find(text, '^%s*data://') or find(text, '^%s*data:text/')
            or find(text, '^%s*data:application/'))
        if scheme and WRAPPERS[scheme] and (data_text or (scheme ~= 'data' and find(text, '^%s*[%a][%w%.%+%-]*://'))) then
            return common.around(text, 1)
        end
        local remote = find(text, '^%s*https?://') or find(text, '^%s*ftp://')
        if remote and item.name and INCLUDE_NAMES[item.name:lower()] then
            local tail = text:match('^%s*%a+://[^?#]*') or ''
            for _, extension in ipairs(SCRIPT_END) do
                if tail:sub(-#extension) == extension then return common.around(text, 1) end
            end
            if find(text, '%?%s*$') then return common.around(text, 1) end
        end
        return nil
    end,
}
