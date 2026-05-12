package yahoo

import "errors"

// ErrRateLimited indicates Yahoo returned a 429 Too Many Requests response.
var ErrRateLimited = errors.New("yahoo: rate limited (429)")
