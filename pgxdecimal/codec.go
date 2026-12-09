// Package pgxdecimal registers zerodecimal's types with pgx v5, so that
// PostgreSQL NUMERIC values travel between the database and Decimal,
// NullDecimal, StrictSQLDecimal and StrictNullDecimal without going through
// math/big, pgtype.Numeric or an intermediate string.
//
// Call Register once on each connection's type map before the connection is
// used: after pgx.Connect, or in pgxpool.Config.AfterConnect.
//
// # Wire formats
//
// The codec prefers PostgreSQL's binary format, so pgx's extended protocol
// sends parameters and receives result columns in it, and CopyFrom always
// uses it. Binary values decode with [zerodecimal.ParsePgNumeric] and encode
// with [zerodecimal.Decimal.AppendPgNumeric], whose display scale (dscale) is
// the Decimal's Prec. The text format, which pgx uses for
// QueryExecModeSimpleProtocol and QueryExecModeExec, decodes with
// [zerodecimal.ParseBytes] and encodes with [zerodecimal.Decimal.AppendFixed]
// at Prec places, the same digits the binary encoder sends, so 1.50 stays
// 1.50 in an unconstrained numeric column whichever protocol writes it.
//
// Scans return the canonical value, as parsing does: trailing fractional
// zeros are dropped (1.50 scans as 1.5, Prec 1) and the column's dscale is
// not kept. Binary and text scans of the same value are == for every text
// rendering within ParseBytes' 200-byte input limit. Past it they differ:
// numeric_out spells the display scale out in full, so a value of a column
// whose scale is near 200 or more, such as numeric(1000,500), fails a text
// scan with ErrMaxStrLen, while a binary scan still decodes it, or fails
// with the range error its value calls for.
//
// # NULL
//
// SQL NULL scans into NullDecimal and StrictNullDecimal as Valid = false,
// and into Decimal and StrictSQLDecimal fails with ErrScanNil, leaving the
// destination unchanged. Scanning into a **T target sets it to nil instead,
// as pgx does for every pointer target. An invalid NullDecimal or
// StrictNullDecimal, or a nil pointer of any of the four types, encodes as
// NULL.
//
// # Errors
//
// Scan errors are zerodecimal's sentinels, returned bare, never wrapped, so
// no scan path allocates, failures included; pgx adds the column context
// around them (rows.Scan returns a pgx.ScanArgError), and errors.Is matches
// through it. Encoding cannot fail.
//
// NaN, Infinity and -Infinity fail with ErrInvalidFloat in both formats:
// ParsePgNumeric returns it for the binary encodings, and the codec maps
// numeric_out's renderings of them, which ParseBytes rejects as
// ErrInvalidFormat, to the same sentinel. Other failures are ParsePgNumeric's
// or ParseBytes' own sentinels (ErrInvalidBinaryData, ErrInvalidFormat,
// ErrEmptyString, ErrPrecOutOfRange, ErrOverflow, ErrMaxStrLen). A failed
// scan leaves a Decimal or StrictSQLDecimal unchanged and clears a
// NullDecimal or StrictNullDecimal, as the types' Scan methods do. A typed
// nil destination returns ErrNilReceiver.
//
// # Scope
//
// The codec handles only the four zerodecimal types and their pointers;
// numeric[], numrange and nummultirange values reach it element by element
// through pgx's array, range and multirange codecs, as pgtype.Array,
// pgtype.Range and pgtype.Multirange of the four types. It delegates every
// other Go type to the numeric codec registered before it
// (pgtype.NumericCodec unless something else was registered), so
// pgtype.Numeric, float64, int64, string and the other targets behave as
// before. rows.Values still returns pgtype.Numeric, so a NaN, an infinity or
// a value past 128 bits does not fail a whole row read through it. Columns
// of other types, such as float8 or int8, never reach the codec: pgx scans
// them into the four types through their Scan methods, so StrictSQLDecimal
// and StrictNullDecimal still reject a float8 column with ErrScanFloat.
//
// # Compared with pgtype.Numeric
//
// For the bytes PostgreSQL sends, both codecs decode the same value: the
// binary decoder follows numeric_recv, and pgxdecimal's tests hold it to
// pgx's encoder and decoder. They part only on input PostgreSQL never sends,
// where pgx's decoder is laxer than numeric_recv: a digit of 10000 or more,
// an unknown sign word, a dscale above 16383, and bytes after a NaN, an
// infinity or a zero are ErrInvalidBinaryData here but decode in pgx, and
// digits past dscale 0 are truncated here, as numeric_recv truncates them,
// but kept by pgx. A scan thus returns what PostgreSQL would store for the
// same bytes. pgtype.Numeric also holds NaN, ±Infinity and values of any
// size; a zerodecimal.Decimal holds 128 bits at up to MaxPrec (19)
// fractional digits, and scans of anything else fail with the sentinels
// above.
//
// # Versions
//
// pgxdecimal is a Go module of its own, tagged pgxdecimal/vX.Y.Z, so that
// zerodecimal itself never requires pgx. Each release requires a zerodecimal
// release that provides ParsePgNumeric and AppendPgNumeric, and its go.mod
// has no replace directive. To build it against the zerodecimal source next
// to it, use an uncommitted workspace at the repository root: go work init .
// ./pgxdecimal, plus, while the required version is not yet tagged,
// go work edit -replace github.com/AlexandrosKyriakakis/zerodecimal@vX.Y.Z=./
// for that version.
package pgxdecimal

import (
	"database/sql/driver"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	zerodecimal "github.com/AlexandrosKyriakakis/zerodecimal"
)

// Register maps zerodecimal.Decimal, NullDecimal, StrictSQLDecimal and
// StrictNullDecimal (value and pointer forms) to PostgreSQL numeric in m.
// Call it once per connection type map (e.g. after pgx.Connect, or in
// pgxpool.Config.AfterConnect).
//
// The numeric column prefers the binary format whenever the codec Register
// wraps supports binary, overriding that codec's own preference; over a
// text-only codec it stays in text.
//
// Register wraps the codec m has registered for numeric at the time of the
// call and leaves every other Go type to it, so it composes with numeric
// registrations made before it; a numeric codec registered after it
// replaces it. A second call on the same map does nothing; on a copy made
// with Map.Copy, which keeps registered types but not Go-type mappings, it
// restores the mappings below.
//
// Where pgx knows no OID, it looks the Go type up instead: the simple
// protocol and QueryExecModeExec encode arguments for OID 0, and a column of
// an unregistered type has no codec. For those, Register maps the four types
// and their pointers to numeric, their slice and pgtype.Array forms to
// numeric[], pgtype.Range of them to numrange (and their slice and array
// forms to numrange[]) and pgtype.Multirange of those ranges to
// nummultirange, as pgx maps pgtype.Numeric. With the OID known, ranges,
// multiranges and arrays reach the codec element by element whether or not
// their Go type is mapped.
func Register(m *pgtype.Map) {
	name, next := "numeric", pgtype.Codec(pgtype.NumericCodec{})
	if t, ok := m.TypeForOID(pgtype.NumericOID); ok {
		name, next = t.Name, t.Codec
	}
	if _, done := next.(*codec); !done {
		m.RegisterType(&pgtype.Type{Name: name, OID: pgtype.NumericOID, Codec: &codec{next: next}})
	} else if _, mapped := m.TypeForValue(zerodecimal.Decimal{}); mapped {
		return
	}
	names := defaultNames{
		numeric:       name,
		numericArray:  typeName(m, pgtype.NumericArrayOID, "_numeric"),
		numrange:      typeName(m, pgtype.NumrangeOID, "numrange"),
		numrangeArray: typeName(m, pgtype.NumrangeArrayOID, "_numrange"),
		multirange:    typeName(m, pgtype.NummultirangeOID, "nummultirange"),
	}
	registerDefaults[zerodecimal.Decimal](m, names)
	registerDefaults[zerodecimal.NullDecimal](m, names)
	registerDefaults[zerodecimal.StrictSQLDecimal](m, names)
	registerDefaults[zerodecimal.StrictNullDecimal](m, names)
}

// defaultNames are the PostgreSQL type names Register maps Go types to.
type defaultNames struct {
	numeric, numericArray, numrange, numrangeArray, multirange string
}

// typeName returns the name m has registered for oid, or fallback, pgx's
// default name for it.
func typeName(m *pgtype.Map, oid uint32, fallback string) string {
	if t, ok := m.TypeForOID(oid); ok {
		return t.Name
	}
	return fallback
}

// registerDefaults maps T and pgtype.Range[T] in every variant
// registerVariants covers, and pgtype.Multirange of those ranges and its
// pointer, as pgx maps its own numeric types. pgx registers no type for
// nummultirange[], so the multirange has no array forms.
func registerDefaults[T any](m *pgtype.Map, n defaultNames) {
	registerVariants[T](m, n.numeric, n.numericArray)
	registerVariants[pgtype.Range[T]](m, n.numrange, n.numrangeArray)
	var mr pgtype.Multirange[pgtype.Range[T]]
	m.RegisterDefaultPgType(mr, n.multirange)
	m.RegisterDefaultPgType(&mr, n.multirange)
}

// registerVariants maps T and *T to name, and the slice and array forms of
// either to arrayName: the variants pgx registers for each of its own types.
func registerVariants[T any](m *pgtype.Map, name, arrayName string) {
	var (
		value    T
		slice    []T
		ptrs     []*T
		arr      pgtype.Array[T]
		arrPtrs  pgtype.Array[*T]
		flat     pgtype.FlatArray[T]
		flatPtrs pgtype.FlatArray[*T]
	)
	m.RegisterDefaultPgType(value, name)
	m.RegisterDefaultPgType(&value, name)
	for _, v := range []any{slice, &slice, ptrs, &ptrs, arr, &arr, arrPtrs, &arrPtrs, flat, &flat, flatPtrs, &flatPtrs} {
		m.RegisterDefaultPgType(v, arrayName)
	}
}

// codec plans the four zerodecimal types itself and delegates everything
// else to next, the numeric codec it replaced.
type codec struct {
	next pgtype.Codec
}

// FormatSupported and PreferredFormat follow next, so wrapping a codec that
// supports only text (pgtype.TextFormatOnlyCodec) keeps the column in text.
func (c *codec) FormatSupported(format int16) bool {
	return (format == pgtype.TextFormatCode || format == pgtype.BinaryFormatCode) && c.next.FormatSupported(format)
}

func (c *codec) PreferredFormat() int16 {
	if c.next.FormatSupported(pgtype.BinaryFormatCode) {
		return pgtype.BinaryFormatCode
	}
	return c.next.PreferredFormat()
}

func (c *codec) PlanEncode(m *pgtype.Map, oid uint32, format int16, value any) pgtype.EncodePlan {
	switch value.(type) {
	case zerodecimal.Decimal, *zerodecimal.Decimal,
		zerodecimal.StrictSQLDecimal, *zerodecimal.StrictSQLDecimal,
		zerodecimal.NullDecimal, *zerodecimal.NullDecimal,
		zerodecimal.StrictNullDecimal, *zerodecimal.StrictNullDecimal:
		switch format {
		case pgtype.BinaryFormatCode:
			return encodePlan{encode: zerodecimal.Decimal.AppendPgNumeric}
		case pgtype.TextFormatCode:
			return encodePlan{encode: appendText}
		}
		return nil
	}
	return c.next.PlanEncode(m, oid, format, value)
}

func (c *codec) PlanScan(m *pgtype.Map, oid uint32, format int16, target any) pgtype.ScanPlan {
	switch target.(type) {
	case *zerodecimal.Decimal, *zerodecimal.StrictSQLDecimal,
		*zerodecimal.NullDecimal, *zerodecimal.StrictNullDecimal:
		switch format {
		case pgtype.BinaryFormatCode:
			return scanPlan{decode: zerodecimal.ParsePgNumeric}
		case pgtype.TextFormatCode:
			return scanPlan{decode: parseText}
		}
		return nil
	}
	return c.next.PlanScan(m, oid, format, target)
}

func (c *codec) DecodeDatabaseSQLValue(m *pgtype.Map, oid uint32, format int16, src []byte) (driver.Value, error) {
	return c.next.DecodeDatabaseSQLValue(m, oid, format, src)
}

func (c *codec) DecodeValue(m *pgtype.Map, oid uint32, format int16, src []byte) (any, error) {
	return c.next.DecodeValue(m, oid, format, src)
}

// appendText writes d with exactly Prec fractional digits, trailing zeros
// included, which numeric_in reads back at the dscale AppendPgNumeric sends.
func appendText(d zerodecimal.Decimal, b []byte) []byte {
	return d.AppendFixed(b, d.Prec())
}

// parseText decodes numeric_out's rendering. ParseBytes rejects NaN,
// Infinity and -Infinity with ErrInvalidFormat; they become ErrInvalidFloat,
// the sentinel ParsePgNumeric returns for their binary encodings, so the
// special values fail alike on both protocols. Only these exact renderings
// are mapped: numeric_out spells them no other way.
func parseText(src []byte) (zerodecimal.Decimal, error) {
	d, err := zerodecimal.ParseBytes(src)
	if err != nil {
		switch string(src) {
		case textNaN, textInfinity, textNegInfinity:
			return zerodecimal.Decimal{}, zerodecimal.ErrInvalidFloat
		}
	}
	return d, err
}

// numeric_out's renderings of the special values.
const (
	textNaN         = "NaN"
	textInfinity    = "Infinity"
	textNegInfinity = "-Infinity"
)

// encodePlan encodes a value of any of the eight planned forms with encode.
type encodePlan struct {
	encode func(zerodecimal.Decimal, []byte) []byte
}

func (p encodePlan) Encode(value any, buf []byte) ([]byte, error) {
	var d zerodecimal.Decimal
	switch v := value.(type) {
	case zerodecimal.Decimal:
		d = v
	case *zerodecimal.Decimal:
		if v == nil {
			return nil, nil
		}
		d = *v
	case zerodecimal.StrictSQLDecimal:
		d = v.Decimal
	case *zerodecimal.StrictSQLDecimal:
		if v == nil {
			return nil, nil
		}
		d = v.Decimal
	case zerodecimal.NullDecimal:
		if !v.Valid {
			return nil, nil
		}
		d = v.Decimal
	case *zerodecimal.NullDecimal:
		if v == nil || !v.Valid {
			return nil, nil
		}
		d = v.Decimal
	case zerodecimal.StrictNullDecimal:
		if !v.Valid {
			return nil, nil
		}
		d = v.Decimal
	case *zerodecimal.StrictNullDecimal:
		if v == nil || !v.Valid {
			return nil, nil
		}
		d = v.Decimal
	default:
		return nil, fmt.Errorf("pgxdecimal: cannot encode %T", value)
	}
	return p.encode(d, buf), nil
}

// scanPlan scans into any of the four planned destination types with decode,
// following each type's Scan contract for NULL and for errors.
type scanPlan struct {
	decode func([]byte) (zerodecimal.Decimal, error)
}

func (p scanPlan) Scan(src []byte, dst any) error {
	switch dst := dst.(type) {
	case *zerodecimal.Decimal:
		if dst == nil {
			return zerodecimal.ErrNilReceiver
		}
		if src == nil {
			return zerodecimal.ErrScanNil
		}
		d, err := p.decode(src)
		if err != nil {
			return err
		}
		*dst = d
	case *zerodecimal.StrictSQLDecimal:
		if dst == nil {
			return zerodecimal.ErrNilReceiver
		}
		if src == nil {
			return zerodecimal.ErrScanNil
		}
		d, err := p.decode(src)
		if err != nil {
			return err
		}
		*dst = zerodecimal.NewStrictSQLDecimal(d)
	case *zerodecimal.NullDecimal:
		if dst == nil {
			return zerodecimal.ErrNilReceiver
		}
		if src == nil {
			*dst = zerodecimal.NullDecimal{}
			return nil
		}
		d, err := p.decode(src)
		if err != nil {
			*dst = zerodecimal.NullDecimal{}
			return err
		}
		*dst = zerodecimal.NewNullDecimal(d)
	case *zerodecimal.StrictNullDecimal:
		if dst == nil {
			return zerodecimal.ErrNilReceiver
		}
		if src == nil {
			*dst = zerodecimal.StrictNullDecimal{}
			return nil
		}
		d, err := p.decode(src)
		if err != nil {
			*dst = zerodecimal.StrictNullDecimal{}
			return err
		}
		*dst = zerodecimal.NewStrictNullDecimal(d)
	default:
		return fmt.Errorf("pgxdecimal: cannot scan into %T", dst)
	}
	return nil
}
