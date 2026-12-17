-- M7-02: filter types other than the rate and challenge filters register here; the engine
-- fails closed on a type that is not listed. URL_AUTH came with M7-03.
return {
    URL_AUTH = require('cdn.cc.url_auth').handle,
}
