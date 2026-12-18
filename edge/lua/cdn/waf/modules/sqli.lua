-- M7-08 / §9.14 SQL 注入: libinjection reads the value as SQL in the three ways a value can end up
-- inside a statement (bare, single-quoted, double-quoted). A failure of the library is not "clean".
local common = require('cdn.waf.common')

return {
    id = 'sqli',
    attack = 'sql_injection',
    needs_detector = true,
    steps = { 'url', 'html', 'escapes', 'nul' },
    kinds = common.kinds(common.VALUES, common.NAMES, { 'header', 'body', 'xml_body' }),
    check = function(view, _, ctx)
        local hit, err = ctx.detector.sqli(view)
        if hit == nil then return nil, err end
        if hit then return view end
        return nil
    end,
}
