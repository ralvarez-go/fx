package fx

import "errors"

// Distinct domain sentinel errors. Returned wrapped in errkind.New so callers can
// check both errors.Is(err, fx.Err...) and errkind.KindOf(err).
var (
	// ErrSourceNotFound reports a missing rate source.
	ErrSourceNotFound = errors.New("fx: rate source not found")
	// ErrRateNotFound reports a missing rate observation.
	ErrRateNotFound = errors.New("fx: rate observation not found")
	// ErrSourceExists reports a duplicate rate source code.
	ErrSourceExists = errors.New("fx: rate source already exists")
	// ErrInvalidSource reports an invalid rate source definition or code.
	ErrInvalidSource = errors.New("fx: invalid rate source")
	// ErrInvalidRate reports an invalid rate value (non-positive or out of precision bounds).
	ErrInvalidRate = errors.New("fx: invalid rate value")
	// ErrInvalidDate reports an invalid calendar date or date range.
	ErrInvalidDate = errors.New("fx: invalid calendar date")
	// ErrCurrencyMismatch reports a quote request whose currencies do not match the source pair.
	ErrCurrencyMismatch = errors.New("fx: currencies do not match source pair")
	// ErrNilProvider reports a nil RateProvider passed to SyncFromProvider.
	ErrNilProvider = errors.New("fx: rate provider is nil")
	// ErrNilStore reports a nil Store configured on Service.
	ErrNilStore = errors.New("fx: store is nil")
)
