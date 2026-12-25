package fx

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"go.ralva.dev/lib/errkind"
)

const (
	// DefaultFreshnessSLA is the default maximum observation age before it is flagged stale.
	DefaultFreshnessSLA = 24 * time.Hour
	// DefaultHistoryLimit is used when ListHistory is called with limit <= 0.
	DefaultHistoryLimit = 90
	// MaxHistoryLimit caps the number of observations returned by ListHistory.
	MaxHistoryLimit = 1000
	// MaxRateScale is the maximum fractional precision stored (NUMERIC(20,8)).
	MaxRateScale = 8
	// MaxRateIntegerDigits is the maximum integer precision stored (NUMERIC(20,8)).
	MaxRateIntegerDigits = 12

	// SourceCodeBCVUSD is the official BCV USD/VES rate source.
	SourceCodeBCVUSD = "bcv_usd"
	// SourceCodeBCVEUR is the official BCV EUR/VES rate source.
	SourceCodeBCVEUR = "bcv_eur"
	// SourceCodeBinance is the parallel-market USD/VES proxy rate source.
	SourceCodeBinance = "binance"
	// SourceCodeStreet is the manual-only street USD/VES rate source.
	SourceCodeStreet = "street"

	// ManualProviderLabel is the default raw_provider recorded for manual entries.
	ManualProviderLabel = "manual"
)

var (
	// DefaultLocation is the business timezone used to derive calendar dates when omitted.
	DefaultLocation = mustLoadLocation("America/Caracas")

	sourceCodePattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{1,63}$`)
	currencyCodePattern = regexp.MustCompile(`^[A-Z0-9]{2,12}$`)
	maxRateValue        = decimal.New(1, MaxRateIntegerDigits) // 10^12; rate must be strictly less
)

// CalendarDate is a timezone-free calendar date (YYYY-MM-DD).
type CalendarDate struct {
	Year  int
	Month time.Month
	Day   int
}

// NewCalendarDate validates and constructs a CalendarDate.
func NewCalendarDate(year int, month time.Month, day int) (CalendarDate, error) {
	d := CalendarDate{Year: year, Month: month, Day: day}
	if !d.Valid() {
		return CalendarDate{}, invalid(fmt.Errorf("%w: %04d-%02d-%02d", ErrInvalidDate, year, month, day))
	}
	return d, nil
}

// CalendarDateFromTime projects t into loc and extracts its calendar day.
// If loc is nil, DefaultLocation is used.
func CalendarDateFromTime(t time.Time, loc *time.Location) CalendarDate {
	if loc == nil {
		loc = DefaultLocation
	}
	local := t.In(loc)
	y, m, d := local.Date()
	return CalendarDate{Year: y, Month: m, Day: d}
}

// ParseCalendarDate parses an ISO-8601 calendar date string (YYYY-MM-DD).
func ParseCalendarDate(s string) (CalendarDate, error) {
	t, err := time.Parse(time.DateOnly, strings.TrimSpace(s))
	if err != nil {
		return CalendarDate{}, invalid(fmt.Errorf("%w: %q", ErrInvalidDate, s))
	}
	y, m, d := t.Date()
	return CalendarDate{Year: y, Month: m, Day: d}, nil
}

// IsZero reports whether d is unset.
func (d CalendarDate) IsZero() bool {
	return d.Year == 0 && d.Month == 0 && d.Day == 0
}

// Valid reports whether d represents a real Gregorian calendar date.
func (d CalendarDate) Valid() bool {
	if d.Year < 1 || d.Year > 9999 || d.Month < time.January || d.Month > time.December || d.Day < 1 || d.Day > 31 {
		return false
	}
	t := time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC)
	y, m, day := t.Date()
	return y == d.Year && m == d.Month && day == d.Day
}

// String formats d as YYYY-MM-DD, or empty string when zero.
func (d CalendarDate) String() string {
	if d.IsZero() {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day)
}

// Time returns midnight for d in loc (UTC when loc is nil).
func (d CalendarDate) Time(loc *time.Location) time.Time {
	if loc == nil {
		loc = time.UTC
	}
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, loc)
}

// Compare returns -1 if d < other, 0 if equal, and +1 if d > other.
func (d CalendarDate) Compare(other CalendarDate) int {
	switch {
	case d.Year != other.Year:
		return cmpInt(d.Year, other.Year)
	case d.Month != other.Month:
		return cmpInt(int(d.Month), int(other.Month))
	default:
		return cmpInt(d.Day, other.Day)
	}
}

// Before reports whether d precedes other.
func (d CalendarDate) Before(other CalendarDate) bool { return d.Compare(other) < 0 }

// After reports whether d follows other.
func (d CalendarDate) After(other CalendarDate) bool { return d.Compare(other) > 0 }

// RateSource configures one exchange-rate source and currency pair.
type RateSource struct {
	CreatedAt     time.Time
	UpdatedAt     time.Time
	Code          string
	Name          string
	BaseCurrency  string
	QuoteCurrency string
	FreshnessSLA  time.Duration
	ID            uuid.UUID
	IsAutomated   bool
	Active        bool
}

// RateObservation is a daily exchange-rate observation for a RateSource.
type RateObservation struct {
	ObservedAt    time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
	Rate          decimal.Decimal
	SourceCode    string
	BaseCurrency  string
	QuoteCurrency string
	RawProvider   string
	SetBy         string
	EffectiveDate CalendarDate
	ID            uuid.UUID
	SourceID      uuid.UUID
	IsAutomated   bool
	Stale         bool
}

// FetchedRate is a single observation returned by a RateProvider.
type FetchedRate struct {
	ObservedAt    time.Time
	Rate          decimal.Decimal
	SourceCode    string
	RawProvider   string
	EffectiveDate CalendarDate
}

// ConversionQuote is an advisory conversion result paired with the observation to freeze.
type ConversionQuote struct {
	Amount          decimal.Decimal
	ConvertedAmount decimal.Decimal
	SourceCode      string
	FromCurrency    string
	ToCurrency      string
	Observation     RateObservation
	Inverted        bool
	Stale           bool
}

// CreateSourceParams describes a new rate source to register.
type CreateSourceParams struct {
	Code          string
	Name          string
	BaseCurrency  string
	QuoteCurrency string
	FreshnessSLA  time.Duration
	IsAutomated   bool
	Active        bool
}

// UpsertRateParams describes a manual rate entry or override.
type UpsertRateParams struct {
	ObservedAt    time.Time
	Rate          decimal.Decimal
	SourceCode    string
	RawProvider   string
	SetBy         string
	EffectiveDate CalendarDate
}

// UpsertRateRecord is the validated persistence payload passed to Store.UpsertRate.
type UpsertRateRecord struct {
	ObservedAt    time.Time
	Rate          decimal.Decimal
	Source        RateSource
	RawProvider   string
	SetBy         string
	EffectiveDate CalendarDate
	IsAutomated   bool
}

// ListHistoryParams filters historical observations for one source.
type ListHistoryParams struct {
	SourceCode string
	From       CalendarDate
	To         CalendarDate
	Limit      int
}

// QuoteParams asks for a currency conversion using a source rate.
type QuoteParams struct {
	Amount       decimal.Decimal
	SourceCode   string
	FromCurrency string
	ToCurrency   string
	AsOf         CalendarDate
}

// SyncResult summarizes one RateProvider sync run.
type SyncResult struct {
	Provider            string
	Fetched             int
	Updated             int
	SkippedManual       int
	SkippedInactive     int
	SkippedUnknown      int
	SkippedInvalid      int
	UpdatedObservations []RateObservation
}

// DefaultSources returns the canonical seeded rate sources matching repuestos-edge-insiders.
func DefaultSources() []CreateSourceParams {
	return []CreateSourceParams{
		{
			Code:          SourceCodeBCVUSD,
			Name:          "BCV USD",
			BaseCurrency:  "USD",
			QuoteCurrency: "VES",
			IsAutomated:   true,
			FreshnessSLA:  DefaultFreshnessSLA,
			Active:        true,
		},
		{
			Code:          SourceCodeBCVEUR,
			Name:          "BCV EUR",
			BaseCurrency:  "EUR",
			QuoteCurrency: "VES",
			IsAutomated:   true,
			FreshnessSLA:  DefaultFreshnessSLA,
			Active:        true,
		},
		{
			Code:          SourceCodeBinance,
			Name:          "Binance P2P (Proxy)",
			BaseCurrency:  "USD",
			QuoteCurrency: "VES",
			IsAutomated:   true,
			FreshnessSLA:  DefaultFreshnessSLA,
			Active:        true,
		},
		{
			Code:          SourceCodeStreet,
			Name:          "Street",
			BaseCurrency:  "USD",
			QuoteCurrency: "VES",
			IsAutomated:   false,
			FreshnessSLA:  DefaultFreshnessSLA,
			Active:        true,
		},
	}
}

// ValidateSourceCode checks that code matches the canonical source-code format.
func ValidateSourceCode(code string) error {
	if !sourceCodePattern.MatchString(code) {
		return invalid(fmt.Errorf("%w: invalid source code %q", ErrInvalidSource, code))
	}
	return nil
}

// NormalizeCurrencyCode trims and uppercases a currency code.
func NormalizeCurrencyCode(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

// ValidateCurrencyCode checks that code is 2-12 uppercase ASCII alphanumeric characters.
func ValidateCurrencyCode(code string) error {
	if !currencyCodePattern.MatchString(code) {
		return invalid(fmt.Errorf("%w: invalid currency code %q", ErrInvalidSource, code))
	}
	return nil
}

// ValidateRate ensures rate is strictly positive and fits in NUMERIC(20,8).
func ValidateRate(rate decimal.Decimal) error {
	if !rate.IsPositive() {
		return invalid(fmt.Errorf("%w: rate must be positive", ErrInvalidRate))
	}
	if rate.Exponent() < -MaxRateScale {
		return invalid(fmt.Errorf("%w: rate exceeds %d fractional digits", ErrInvalidRate, MaxRateScale))
	}
	if rate.GreaterThanOrEqual(maxRateValue) {
		return invalid(fmt.Errorf("%w: rate exceeds %d integer digits", ErrInvalidRate, MaxRateIntegerDigits))
	}
	return nil
}

// IsStale reports whether an observation observed at observedAt exceeds sla at now.
func IsStale(observedAt, now time.Time, sla time.Duration) bool {
	if sla <= 0 || observedAt.IsZero() {
		return false
	}
	return now.Sub(observedAt) > sla
}

func mustLoadLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.FixedZone("VET", -4*60*60)
	}
	return loc
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func invalid(err error) error {
	return errkind.New(errkind.KindInvalid, err)
}

// PairToken returns the normalized lowercase NATS subject token for the pair
// (for example "usd-ves").
func (o RateObservation) PairToken() string {
	return strings.ToLower(strings.TrimSpace(o.BaseCurrency) + "-" + strings.TrimSpace(o.QuoteCurrency))
}
