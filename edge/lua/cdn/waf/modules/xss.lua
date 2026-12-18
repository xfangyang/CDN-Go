-- M7-08 / §9.14 XSS: libinjection reads the value as HTML in the contexts a browser may parse it in.
local common = require('cdn.waf.common')

return {
    id = 'xss',
    attack = 'xss',
    needs_detector = true,
    steps = { 'url', 'html', 'escapes', 'nul' },
    kinds = common.kinds(common.VALUES, common.NAMES, { 'header', 'body', 'path', 'filename' }),
    check = function(view, _, ctx)
        local hit, err = ctx.detector.xss(view)
        if hit == nil then return nil, err end
        if hit then return view end
        -- What libinjection does not look for: a script URI (also split by blanks the browser ignores) and
        -- an event handler in a tag whose attributes are separated by slashes.
        local compact = view:gsub('[\t\r\n%z]', ''):lower()
        for _, scheme in ipairs({ 'javascript:', 'vbscript:', 'livescript:' }) do
            local at = compact:find(scheme, 1, true)
            if at then
                local rest = compact:sub(at + #scheme, at + #scheme + 80)
                if rest:find('^%s*[%w_%.%$]*%s*%(') or rest:find('^%s*/%*') or rest:find('^%s*`') then return compact end
            end
        end
        if compact:find('^%s*data:text/html') or compact:find('^%s*data:application/xhtml') then return compact end
        if compact:find('<[%a][%w:%-]*[%s/][^>]*[%s/\'"]on%a+%s*=') then return compact end
        return nil
    end,
}
