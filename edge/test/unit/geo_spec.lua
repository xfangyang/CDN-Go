-- M8 / R-CC-06 / R-STAT-06: region lookups in the ip2region xdb, and 未知 for what it does not know.
local geo = require('cdn.geo')

local function le(value, bytes)
    local out = {}
    for _ = 1, bytes do
        out[#out + 1] = string.char(value % 256)
        value = math.floor(value / 256)
    end
    return table.concat(out)
end

local function number(ip)
    local a, b, c, d = ip:match('(%d+)%.(%d+)%.(%d+)%.(%d+)')
    return a * 16777216 + b * 65536 + c * 256 + d
end

-- database builds a structure 3.0 IPv4 xdb from {first, last, region} ranges that each stay inside
-- one /16; ranges of the same /16 are given in order.
local function database(ranges)
    local header = le(3, 2) .. le(1, 2) .. le(0, 4) .. le(0, 4) .. le(0, 4) .. le(4, 2) .. le(4, 2)
    header = header .. string.rep('\0', 256 - #header)
    local base = 256 + 256 * 256 * 8
    local regions, at = {}, {}
    local offset = base
    for _, range in ipairs(ranges) do
        at[#at + 1] = offset
        regions[#regions + 1] = range[3]
        offset = offset + #range[3]
    end
    local segments, cells = {}, {}
    for i, range in ipairs(ranges) do
        local first, last = number(range[1]), number(range[2])
        local cell = math.floor(first / 65536)
        local position = offset + (i - 1) * 14
        cells[cell] = cells[cell] or { position, position }
        cells[cell][2] = position
        segments[#segments + 1] = le(first, 4) .. le(last, 4) .. le(#range[3], 2) .. le(at[i], 4)
    end
    local index, empty = {}, string.rep('\0', 8)
    for cell = 0, 65535 do
        index[#index + 1] = cells[cell] and (le(cells[cell][1], 4) .. le(cells[cell][2], 4)) or empty
    end
    return header .. table.concat(index) .. table.concat(regions) .. table.concat(segments)
end

describe('M8 region database', function()
    local content = database({
        { '1.2.0.0', '1.2.3.255', '中国|广东省|广州市|电信|CN' },
        { '1.2.4.0', '1.2.4.255', 'Japan|Tokyo|0|0|JP' },
        { '1.2.8.0', '1.2.255.255', 'United States|California|Mountain View|Google LLC|US' },
        { '10.0.0.0', '10.0.255.255', 'Reserved|Reserved|Reserved|0|0' },
    })

    before_each(function() assert.is_true(geo.use(content)) end)

    it('finds the range an address is in, including both ends', function()
        assert.are.same({ country = 'CN', province = '广东省', city = '广州市', isp = '电信' }, geo.lookup('1.2.0.0'))
        assert.are.equal('CN', geo.lookup('1.2.3.255').country)
        assert.are.equal('JP', geo.lookup('1.2.4.0').country)
        assert.are.equal('Google LLC', geo.lookup('1.2.200.7').isp)
        assert.are.equal('CN', geo.lookup('::ffff:1.2.0.9').country)
    end)

    it('R-STAT-06 leaves unknown parts empty instead of guessing', function()
        assert.are.same({ country = 'JP', province = 'Tokyo' }, geo.lookup('1.2.4.9'))
        assert.are.same({}, geo.lookup('10.0.1.1'))
        assert.are.same({}, geo.lookup('1.2.5.1'))       -- between two ranges
        assert.are.same({}, geo.lookup('8.8.8.8'))       -- a /16 with no data
        assert.are.same({}, geo.lookup('2001:db8::1'))   -- IPv6 is not in this database
        assert.are.same({}, geo.lookup('300.1.1.1'))
        assert.are.same({}, geo.lookup(nil))
    end)

    it('refuses a file that is not an IPv4 xdb', function()
        assert.is_false(geo.use('not a database'))
        assert.is_false(geo.load('/nonexistent/ip2region.xdb'))
        assert.are.same({}, geo.lookup('1.2.0.1'))
    end)

    it('looks a client up once per request', function()
        local previous = _G.ngx
        _G.ngx = { ctx = {} }
        assert.are.equal('CN', geo.attach('1.2.0.1').country)
        assert.are.equal('CN', geo.attach('1.2.4.1').country)
        _G.ngx = previous
    end)
end)
