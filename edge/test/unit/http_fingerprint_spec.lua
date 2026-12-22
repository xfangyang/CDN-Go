-- M8: the HTTP fingerprint keeps what belongs to the client software and drops what varies.
local fingerprint = require('cdn.http_fingerprint')

local headers = { ['accept-encoding'] = 'gzip, br', ['accept-language'] = 'zh-CN' }

describe('M8 HTTP fingerprint', function()
    it('reads header names in the order sent', function()
        assert.are.same({ 'Host', 'User-Agent', 'Accept' },
            fingerprint.names_of('GET /a:b HTTP/1.1\r\nHost: x\r\nUser-Agent: y\r\nAccept: */*\r\n\r\n'))
    end)

    it('ignores headers that change between requests of the same client', function()
        local plain = fingerprint.encode(1.1, { 'Host', 'User-Agent', 'Accept' }, headers)
        local busy = fingerprint.encode(1.1, { 'Host', 'User-Agent', 'Cookie', 'Accept', 'Referer', 'Range',
            'Sec-Fetch-Mode', 'If-None-Match', 'Authorization' }, headers)
        assert.are.equal(plain, busy)
        assert.are.equal('1.1|host,user-agent,accept|gzip, br|zh-CN', plain)
    end)

    it('tells different software apart', function()
        local first = fingerprint.encode(1.1, { 'host', 'user-agent', 'accept' }, headers)
        assert.are_not.equal(first, fingerprint.encode(1.1, { 'user-agent', 'host', 'accept' }, headers))
        assert.are_not.equal(first, fingerprint.encode(2.0, { 'host', 'user-agent', 'accept' }, headers))
        assert.are_not.equal(first, fingerprint.encode(1.1, { 'host', 'user-agent', 'accept' }, {}))
    end)
end)
