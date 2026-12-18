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
        return nil
    end,
}
