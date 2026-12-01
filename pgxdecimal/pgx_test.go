package pgxdecimal

// These tests hold the codec to pgx's own numeric implementation,
// pgtype.NumericCodec and pgtype.Numeric, an independent big.Int codec for
// the same wire format. The vectors in TestPgxEncoderVectors and
// TestPgxDecoderDifferences are ported from jackc/pgx v5's
// pgtype/numeric_test.go and pgtype/numeric_malformed_test.go, Copyright (c)
// 2013-2021 Jack Christensen, MIT License (THIRD_PARTY_NOTICES.md at the
// repository root reproduces it).

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/big"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"

	zd "github.com/AlexandrosKyriakakis/zerodecimal"
)

// numericOf returns d as a pgtype.Numeric at d's own scale: the signed
// coefficient with exponent -Prec.
func numericOf(t *testing.T, d zd.Decimal) pgtype.Numeric {
	t.Helper()
	digits := strings.Replace(d.StringFixed(d.Prec()), ".", "", 1)
	return pgtype.Numeric{Int: bigInt(t, digits), Exp: -int32(d.Prec()), Valid: true}
}

// decimalOf is the oracle: the Decimal zerodecimal's parsers return for the
// number pgx holds in n, or the sentinel they report for it, in the text
// parser's order: ErrOverflow when the significant digits pass 128 bits,
// then ErrPrecOutOfRange past MaxPrec places, then ErrOverflow for an
// integer scaled past 128 bits. NaN and ±Infinity are ErrInvalidFloat.
func decimalOf(t *testing.T, n pgtype.Numeric) (zd.Decimal, error) {
	t.Helper()
	require.True(t, n.Valid, "a NULL has no value")
	if n.NaN || n.InfinityModifier != pgtype.Finite {
		return zd.Decimal{}, zd.ErrInvalidFloat
	}
	if n.Int == nil || n.Int.Sign() == 0 {
		return zd.Decimal{}, nil
	}
	s := new(big.Int).Abs(n.Int).String()
	digits := strings.TrimRight(s, "0")
	exp := int(n.Exp) + len(s) - len(digits)
	if len(digits) > 39 {
		return zd.Decimal{}, zd.ErrOverflow // at least 10^39 > 2^128
	}
	coef := bigInt(t, digits)
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	switch {
	case coef.Cmp(limit) >= 0:
		return zd.Decimal{}, zd.ErrOverflow
	case exp < -int(zd.MaxPrec):
		return zd.Decimal{}, zd.ErrPrecOutOfRange
	case exp > 38: // coef ≥ 1, so coef·10^exp ≥ 10^39 > 2^128
		return zd.Decimal{}, zd.ErrOverflow
	case exp > 0:
		coef.Mul(coef, new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(exp)), nil))
		if coef.Cmp(limit) >= 0 {
			return zd.Decimal{}, zd.ErrOverflow
		}
		exp = 0
	}
	lo := new(big.Int).And(coef, new(big.Int).SetUint64(math.MaxUint64)).Uint64()
	hi := new(big.Int).Rsh(coef, 64).Uint64()
	d, err := zd.NewFromHiLo(n.Int.Sign() < 0, hi, lo, uint8(-exp))
	require.NoError(t, err)
	return d, nil
}

// requireSameNumber asserts that pgx's n is the finite number d, whatever
// exponent either carries.
func requireSameNumber(t *testing.T, d zd.Decimal, n pgtype.Numeric, msgAndArgs ...any) {
	t.Helper()
	got, err := decimalOf(t, n)
	require.NoError(t, err, msgAndArgs...)
	require.Equal(t, d.Trim(), got, msgAndArgs...)
}

// pgxWire assembles a binary NUMERIC with ndigits taken from the digits.
func pgxWire(weight int16, sign, dscale uint16, digits ...uint16) []byte {
	b := make([]byte, 0, 8+2*len(digits))
	for _, w := range append([]uint16{uint16(len(digits)), uint16(weight), sign, dscale}, digits...) {
		b = binary.BigEndian.AppendUint16(b, w)
	}
	return b
}

// TestPgxEncoderVectors encodes the values of pgx's numeric round-trip,
// JSON, float and exponent-limit tests with pgx's own NumericCodec, in both
// formats, and scans pgx's bytes through the codec. pgx's binary encoder
// keeps zero digits numeric_send strips (and sends zero with weight -1), so
// this decodes encodings the PostgreSQL vectors never show. Each result must
// be the value, or the sentinel, the oracle derives from the number pgx
// encoded; the one exception is pgx's dscale 0x7FFF for exponent -32767,
// which numeric_recv rejects above 0x3FFF, so the codec reports
// ErrInvalidBinaryData. Where wire is set, it pins pgx's exact bytes, which
// the root package's TestParsePgNumericPgxVectors spells out by hand.
func TestPgxEncoderVectors(t *testing.T) {
	plain := pgtype.NewMap()
	m := registeredMap()
	num := func(coef string, exp int32) pgtype.Numeric {
		return pgtype.Numeric{Int: bigInt(t, coef), Exp: exp, Valid: true}
	}
	text := func(s string) pgtype.Numeric {
		var n pgtype.Numeric
		require.NoError(t, n.Scan(s))
		return n
	}
	longest := new(big.Int).Exp(big.NewInt(10), big.NewInt(147454), nil)
	longest.Add(longest, big.NewInt(1))
	const (
		d53 = "43723409723490243842378942378901237502734019231380123"
		f53 = "13423409823409243892349028349023482934092340892390101"
	)
	tests := []struct {
		name string
		n    pgtype.Numeric
		wire []byte // pgx's exact binary encoding, where pinned
		want string // decoded value; "" when err is set
		err  error
	}{
		{name: "1", n: text("1"), wire: wireBytes(t, "0001 0000 0000 0000 0001"), want: "1"},
		{name: "3.14159", n: text("3.14159"), want: "3.14159"},
		{name: "100010001", n: text("100010001"), want: "100010001"},
		{name: "100010001.0001", n: text("100010001.0001"), want: "100010001.0001"},
		{name: "70_digit_integer", n: text("4237234789234789289347892374324872138321894178943189043890124832108934.43219085471578891547854892438945012347981"), err: zd.ErrOverflow},
		{name: "190_digit_fraction", n: text("0.8925092023480223478923478978978937897879595901237890234789243679037419057877231734823098432903527585734549035904590854890345905434578345789347890402348952348905890489054234237489234987723894789234"), err: zd.ErrOverflow},
		{name: "1.23e-187", n: text("0." + strings.Repeat("0", 186) + "123"), err: zd.ErrPrecOutOfRange},
		{name: "67e44535", n: text("67" + strings.Repeat("0", 44535) + ".0"), err: zd.ErrOverflow},
		{name: "54_digits_e23790", n: num("243723409723490243842378942378901237502734019231380123", 23790), err: zd.ErrOverflow},
		{name: "2437e23790", n: num("2437", 23790), err: zd.ErrOverflow},
		{name: "53_digits_e80", n: num(d53, 80), err: zd.ErrOverflow},
		{name: "53_digits_e81", n: num(d53, 81), err: zd.ErrOverflow},
		{name: "53_digits_e82", n: num(d53, 82), err: zd.ErrOverflow},
		{name: "53_digits_e83", n: num(d53, 83), err: zd.ErrOverflow},
		{name: "53_digits_e84", n: num(d53, 84), err: zd.ErrOverflow},
		{name: "54_digits_e-14021", n: num("913423409823409243892349028349023482934092340892390101", -14021), err: zd.ErrOverflow},
		{name: "53_digits_e-90", n: num(f53, -90), err: zd.ErrOverflow},
		{name: "53_digits_e-91", n: num(f53, -91), err: zd.ErrOverflow},
		{name: "53_digits_e-92", n: num(f53, -92), err: zd.ErrOverflow},
		{name: "53_digits_e-93", n: num(f53, -93), err: zd.ErrOverflow},
		{name: "longest_numeric", n: pgtype.Numeric{Int: longest, Exp: -16383, Valid: true}, err: zd.ErrOverflow},
		{name: "NaN", n: pgtype.Numeric{NaN: true, Valid: true}, wire: wireBytes(t, "0000 0000 C000 0000"), err: zd.ErrInvalidFloat},
		{name: "+Infinity", n: pgtype.Numeric{InfinityModifier: pgtype.Infinity, Valid: true}, wire: wireBytes(t, "0000 0000 D000 0000"), err: zd.ErrInvalidFloat},
		{name: "-Infinity", n: pgtype.Numeric{InfinityModifier: pgtype.NegativeInfinity, Valid: true}, wire: wireBytes(t, "0000 0000 F000 0000"), err: zd.ErrInvalidFloat},
		{name: "min_int64", n: pgtype.Numeric{Int: big.NewInt(math.MinInt64), Valid: true}, want: "-9223372036854775808"},
		{name: "max_int64", n: pgtype.Numeric{Int: big.NewInt(math.MaxInt64), Valid: true}, want: "9223372036854775807"},
		{name: "max_uint64", n: pgtype.Numeric{Int: new(big.Int).SetUint64(math.MaxUint64), Valid: true}, want: "18446744073709551615"},
		{name: "-1", n: pgtype.Numeric{Int: big.NewInt(-1), Valid: true}, want: "-1"},
		{name: "zero", n: pgtype.Numeric{Int: big.NewInt(0), Valid: true}, wire: wireBytes(t, "0000 FFFF 0000 0000"), want: "0"},
		{name: "zero_nil_int", n: pgtype.Numeric{Valid: true}, wire: wireBytes(t, "0000 FFFF 0000 0000"), want: "0"},
		{name: "zero_scale_2", n: num("0", -2), wire: wireBytes(t, "0001 FFFF 0000 0002 0000"), want: "0"},
		{name: "1e18", n: text("1000000000000000000"), want: "1000000000000000000"},
		{name: "1234.56789", n: text("1234.56789"), want: "1234.56789"},
		{name: "1.56789", n: text("1.56789"), want: "1.56789"},
		{name: "0.00000000000056789", n: text("0.00000000000056789"), want: "0.00000000000056789"},
		{name: "0.00123000", n: text("0.00123000"), want: "0.00123"},
		{name: "123e-3", n: num("123", -3), want: "0.123"},
		{name: "-1.1", n: text("-1.1"), want: "-1.1"},
		{name: "-1.0231", n: text("-1.0231"), want: "-1.0231"},
		{name: "-10.0231", n: text("-10.0231"), want: "-10.0231"},
		{name: "-0.1", n: text("-0.1"), want: "-0.1"},
		{name: "-0.01", n: text("-0.01"), want: "-0.01"},
		{name: "-0.001", n: text("-0.001"), want: "-0.001"},
		{name: "-99999999999", n: text("-99999999999"), want: "-99999999999"},
		{name: "1e-19", n: num("1", -19), wire: wireBytes(t, "0005 FFFF 0000 0013 0000 0000 0000 0000 000A"), want: "0.0000000000000000001"},
		{name: "1e-20", n: num("1", -20), wire: wireBytes(t, "0005 FFFF 0000 0014 0000 0000 0000 0000 0001"), err: zd.ErrPrecOutOfRange},
		{name: "1.00000000", n: num("100000000", -8), wire: wireBytes(t, "0003 0000 0000 0008 0001 0000 0000"), want: "1"},
		{name: "0.00000001", n: num("1", -8), wire: wireBytes(t, "0002 FFFF 0000 0008 0000 0001"), want: "0.00000001"},
		{name: "-15e3", n: num("-15", 3), wire: wireBytes(t, "0002 0001 4000 0000 0001 1388"), want: "-15000"},
		{name: "1e131071", n: num("1", 131071), wire: wireBytes(t, "0001 7FFF 0000 0000 03E8"), err: zd.ErrOverflow},
		{name: "1e-16383", n: num("1", -16383), wire: pgxWire(-1, 0, 0x3FFF, append(make([]uint16, 4095), 10)...), err: zd.ErrPrecOutOfRange},
		{name: "1e-32767", n: num("1", -32767), wire: pgxWire(-1, 0, 0x7FFF, append(make([]uint16, 8191), 10)...), err: zd.ErrInvalidBinaryData},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if !errors.Is(tc.err, zd.ErrInvalidBinaryData) {
				want, wantErr := decimalOf(t, tc.n)
				require.Equal(t, tc.err, wantErr, "the oracle on pgx's number")
				if tc.err == nil {
					require.Equal(t, zd.RequireFromString(tc.want), want, "the oracle on pgx's number")
				}
			}
			for _, f := range formats {
				src, err := plain.Encode(pgtype.NumericOID, f.code, tc.n, nil)
				require.NoError(t, err)
				wantErr := tc.err
				if f.code == pgtype.BinaryFormatCode {
					if tc.wire != nil {
						require.Equal(t, tc.wire, src, "pgx's binary encoding")
					}
					got, parseErr := zd.ParsePgNumeric(src)
					require.Equal(t, tc.err, parseErr)
					if tc.err == nil {
						require.Equal(t, zd.RequireFromString(tc.want), got)
					}
				} else if len(src) > 200 {
					wantErr = zd.ErrMaxStrLen // numeric_out's rendering is as long
				}
				for _, k := range kinds {
					got, valid, err := scanInto(t, m, k, f.code, src)
					if wantErr != nil {
						requireBare(t, wantErr, err)
						requireScanFailed(t, k, got, valid)
						continue
					}
					require.NoError(t, err, "%s into %s", f.name, k.name)
					require.True(t, valid)
					require.Equal(t, zd.RequireFromString(tc.want), got, "%s into %s", f.name, k.name)
				}
			}
		})
	}
}

// TestPgxAgreesWithCodecEncodings runs the round-trip values through both
// codecs in both directions and formats. pgx must decode the codec's
// encodings to the same number, and its binary-to-text rendering of the
// codec's binary encoding must be AppendFixed's at Prec places, so the codec
// sends the display scale pgx reads back. pgx's own encodings of the same
// number at the same scale must scan through the codec to d.Trim(), and the
// two text encodings must be byte-identical.
func TestPgxAgreesWithCodecEncodings(t *testing.T) {
	t.Parallel()
	plain := pgtype.NewMap()
	m := registeredMap()
	for _, d := range roundTripValues(t) {
		n := numericOf(t, d)
		for _, f := range formats {
			ours, err := m.Encode(pgtype.NumericOID, f.code, d, nil)
			require.NoError(t, err)
			var back pgtype.Numeric
			require.NoError(t, plain.Scan(pgtype.NumericOID, f.code, ours, &back))
			requireSameNumber(t, d, back, "pgx's %s decode of %s", f.name, d)

			theirs, err := plain.Encode(pgtype.NumericOID, f.code, n, nil)
			require.NoError(t, err)
			if f.code == pgtype.BinaryFormatCode {
				var s string
				require.NoError(t, plain.Scan(pgtype.NumericOID, f.code, ours, &s))
				require.Equal(t, d.StringFixed(d.Prec()), s, "pgx's rendering of % x", ours)
				got, parseErr := zd.ParsePgNumeric(theirs)
				require.NoError(t, parseErr, "pgx's encoding % x of %s", theirs, d)
				require.Equal(t, d.Trim(), got, "pgx's encoding % x of %s", theirs, d)
			} else {
				require.Equal(t, string(theirs), string(ours), "text encodings of %s", d)
			}
			got, valid, err := scanInto(t, m, kinds[0], f.code, theirs)
			require.NoError(t, err)
			require.True(t, valid)
			require.Equal(t, d.Trim(), got)
		}
	}

	// Positive exponents, which the codec never writes but pgx does.
	rng := rand.New(rand.NewPCG(0x706778, 0x657870))
	for range 5000 {
		digits := make([]byte, 1+rng.IntN(40))
		for i := range digits {
			digits[i] = byte('0' + rng.IntN(10))
		}
		coef := bigInt(t, string(digits))
		if rng.IntN(2) == 0 {
			coef.Neg(coef)
		}
		n := pgtype.Numeric{Int: coef, Exp: int32(rng.IntN(44)), Valid: true}
		src, err := plain.Encode(pgtype.NumericOID, pgtype.BinaryFormatCode, n, nil)
		require.NoError(t, err)
		want, wantErr := decimalOf(t, n)
		got, err := zd.ParsePgNumeric(src)
		require.Equal(t, wantErr, err, "%se%d as % x", coef, n.Exp, src)
		require.Equal(t, want, got, "%se%d as % x", coef, n.Exp, src)
	}
}

// randSharedWire draws a binary NUMERIC in the domain where pgx's decoder
// reads the bytes as numeric_recv does: digits below 10000, a positive,
// negative, NaN or infinite sign, a length that matches ndigits, and a
// dscale between 1 and 0x3FFF, or 0 when no digit lies past the point (pgx
// applies dscale only when it is positive). Weights and dscales stay small
// enough for pgx's digit-at-a-time scaling.
func randSharedWire(rng *rand.Rand) []byte {
	n := rng.IntN(14)
	if rng.IntN(16) == 0 {
		n = 12 + rng.IntN(20)
	}
	digits := make([]uint16, n)
	for i := range digits {
		switch rng.IntN(10) {
		case 0:
			digits[i] = 0
		case 1:
			digits[i] = 9999
		case 2:
			digits[i] = uint16(1+rng.IntN(9)) * []uint16{1, 10, 100, 1000}[rng.IntN(4)]
		default:
			digits[i] = uint16(rng.IntN(10000))
		}
	}
	if rng.IntN(5) == 0 {
		digits = append(make([]uint16, 1+rng.IntN(3)), digits...)
	}
	if rng.IntN(5) == 0 {
		digits = append(digits, make([]uint16, 1+rng.IntN(3))...)
	}
	weight := rng.IntN(16) - 6
	if rng.IntN(4) == 0 {
		weight = rng.IntN(31) - 15
	}
	sign := uint16(rng.IntN(2)) << 14
	if rng.IntN(25) == 0 {
		sign = []uint16{0xC000, 0xD000, 0xF000}[rng.IntN(3)]
	}
	places := 4 * (len(digits) - weight - 1) // decimal places the digits reach
	var dscale int
	switch rng.IntN(4) {
	case 0:
		dscale = 1 + rng.IntN(40)
	case 1:
		dscale = 100 + rng.IntN(200)
	default:
		dscale = max(places, 0) // numeric_send's own, 0 only when places <= 0
	}
	return pgxWire(int16(weight), sign, uint16(dscale), digits...)
}

// TestPgxDecoderAgreement is a seeded differential test against pgx's
// decoder over the domain the two share (randSharedWire): for every input,
// ParsePgNumeric must return exactly the oracle's verdict on the number pgx
// decodes, truncation to dscale included.
func TestPgxDecoderAgreement(t *testing.T) {
	t.Parallel()
	plain := pgtype.NewMap()
	rng := rand.New(rand.NewPCG(0x706778, 0x6469666620))
	outcomes := map[string]int{}
	for range 50_000 {
		src := randSharedWire(rng)
		var n pgtype.Numeric
		require.NoError(t, plain.Scan(pgtype.NumericOID, pgtype.BinaryFormatCode, src, &n), "pgx: % x", src)
		want, wantErr := decimalOf(t, n)
		got, err := zd.ParsePgNumeric(src)
		require.Equalf(t, wantErr, err, "% x (pgx: %v e%d)", src, n.Int, n.Exp)
		require.Equalf(t, want, got, "% x (pgx: %v e%d)", src, n.Int, n.Exp)
		outcomes[fmt.Sprint(err)]++
	}
	for _, err := range []error{nil, zd.ErrOverflow, zd.ErrPrecOutOfRange, zd.ErrInvalidFloat} {
		require.GreaterOrEqual(t, outcomes[fmt.Sprint(err)], 100, "too few inputs with outcome %v: %v", err, outcomes)
	}
}

// TestPgxDecoderDifferences pins where pgx's decoder (pgtype/numeric.go in
// v5.13.0) reads bytes numeric_recv rejects or stores otherwise, and that
// the codec follows numeric_recv: none of these comes from PostgreSQL, but
// another server or a proxy may send them. If pgx changes, the comparison
// in the package doc needs the same change.
func TestPgxDecoderDifferences(t *testing.T) {
	plain := pgtype.NewMap()
	num := func(coef int64, exp int32) *pgtype.Numeric {
		return &pgtype.Numeric{Int: big.NewInt(coef), Exp: exp, Valid: true}
	}
	tests := []struct {
		name    string
		wire    string // "" for the 65533-digit input built below
		ours    string // ParsePgNumeric's value; "" with oursErr
		oursErr error
		pgx     *pgtype.Numeric // the number pgx decodes; nil with pgxErr
		pgxErr  error           // the oracle's verdict on pgx's NaN or infinity
	}{
		// pgx adds each 16-bit word unchecked (nbaseDigitsToInt64).
		{name: "digit_10000", wire: "0001 0000 0000 0000 2710", oursErr: zd.ErrInvalidBinaryData, pgx: num(10000, 0)},
		// pgx negates for any nonzero sign word.
		{name: "sign_0x8000", wire: "0001 0000 8000 0000 0001", oursErr: zd.ErrInvalidBinaryData, pgx: num(-1, 0)},
		// pgx reads dscale as int16 and applies it only when positive, so
		// 0x4000 pads and 0xFFFF is ignored.
		{name: "dscale_0x4000", wire: "0001 0000 0000 4000 0001", oursErr: zd.ErrInvalidBinaryData, pgx: num(1, 0)},
		{name: "dscale_0xFFFF", wire: "0001 0000 0000 FFFF 0001", oursErr: zd.ErrInvalidBinaryData, pgx: num(1, 0)},
		// pgx returns the special values before it reads the digits.
		{name: "nan_missing_digit", wire: "0001 0000 C000 0000", oursErr: zd.ErrInvalidBinaryData, pgxErr: zd.ErrInvalidFloat},
		{name: "inf_trailing_word", wire: "0000 0000 D000 0000 0001", oursErr: zd.ErrInvalidBinaryData, pgxErr: zd.ErrInvalidFloat},
		// pgx returns zero for ndigits 0 before it checks for trailing bytes.
		{name: "zero_trailing_word", wire: "0000 0000 0000 0000 0001", oursErr: zd.ErrInvalidBinaryData, pgx: num(0, 0)},
		// pgx truncates to dscale only when dscale > 0; numeric_recv
		// truncates to dscale 0 too, and PostgreSQL stores 1 and 0.
		{name: "fraction_past_dscale_0", wire: "0002 0000 0000 0000 0001 1388", ours: "1", pgx: num(15, -1)},
		{name: "ndigits_65533_last_past_dscale_0", ours: "0", pgx: num(1, -4*65532)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var src []byte
			if tc.wire != "" {
				src = wireBytes(t, tc.wire)
			} else {
				digits := make([]uint16, 65533)
				digits[len(digits)-1] = 1
				src = pgxWire(0, 0, 0, digits...)
			}
			got, err := zd.ParsePgNumeric(src)
			if tc.oursErr != nil {
				require.ErrorIs(t, err, tc.oursErr)
			} else {
				require.NoError(t, err)
				require.Equal(t, zd.RequireFromString(tc.ours), got)
			}

			var n pgtype.Numeric
			require.NoError(t, plain.Scan(pgtype.NumericOID, pgtype.BinaryFormatCode, src, &n), "pgx now rejects % x", src)
			if tc.pgxErr != nil {
				_, err := decimalOf(t, n)
				require.Equal(t, tc.pgxErr, err, "pgx's verdict on % x changed", src)
				return
			}
			require.True(t, sameNumeric(n, *tc.pgx), "pgx's number for % x changed: %v e%d", src, n.Int, n.Exp)
		})
	}
}

// sameNumeric reports whether pgx's finite a and b are the same number.
func sameNumeric(a, b pgtype.Numeric) bool {
	x, y := new(big.Int).Set(a.Int), new(big.Int).Set(b.Int)
	ten := big.NewInt(10)
	if a.Exp > b.Exp {
		x.Mul(x, new(big.Int).Exp(ten, big.NewInt(int64(a.Exp-b.Exp)), nil))
	} else {
		y.Mul(y, new(big.Int).Exp(ten, big.NewInt(int64(b.Exp-a.Exp)), nil))
	}
	return x.Cmp(y) == 0
}

// TestRanges pins numrange and nummultirange: pgx's range codecs plan each
// bound on the map, so pgtype.Range of the four types reaches the codec in
// both formats (the text bound keeps its scale, 1.50, and the binary payload
// is AppendPgNumeric's), pgx decodes the codec's ranges to the same numbers,
// a NaN bound fails with ErrInvalidFloat, and Register maps the range and
// multirange types for OID-agnostic contexts as pgx maps
// pgtype.Range[pgtype.Numeric].
func TestRanges(t *testing.T) {
	plain := pgtype.NewMap()
	m := registeredMap()
	lo := zd.RequireFromString("-0.001")
	hi := zd.RequireFromString("1.5").MustRescale(2)
	r := pgtype.Range[zd.Decimal]{Lower: lo, Upper: hi, LowerType: pgtype.Inclusive, UpperType: pgtype.Exclusive, Valid: true}
	open := pgtype.Range[zd.Decimal]{Upper: hi, LowerType: pgtype.Unbounded, UpperType: pgtype.Inclusive, Valid: true}
	for _, f := range formats {
		buf, err := m.Encode(pgtype.NumrangeOID, f.code, r, nil)
		require.NoError(t, err)
		if f.code == pgtype.TextFormatCode {
			require.Equal(t, "[-0.001,1.50)", string(buf))
		} else {
			require.True(t, bytes.Contains(buf, lo.AppendPgNumeric(nil)), "binary lower bound % x", buf)
			require.True(t, bytes.Contains(buf, hi.AppendPgNumeric(nil)), "binary upper bound % x", buf)
		}
		var theirs pgtype.Range[pgtype.Numeric]
		require.NoError(t, plain.Scan(pgtype.NumrangeOID, f.code, buf, &theirs))
		requireSameNumber(t, lo, theirs.Lower)
		requireSameNumber(t, hi, theirs.Upper)

		var back pgtype.Range[zd.Decimal]
		require.NoError(t, m.Scan(pgtype.NumrangeOID, f.code, buf, &back))
		require.Equal(t, pgtype.Range[zd.Decimal]{Lower: lo, Upper: hi.Trim(), LowerType: pgtype.Inclusive, UpperType: pgtype.Exclusive, Valid: true}, back)

		buf, err = m.Encode(pgtype.NumrangeOID, f.code, open, nil)
		require.NoError(t, err)
		var backOpen pgtype.Range[zd.NullDecimal]
		require.NoError(t, m.Scan(pgtype.NumrangeOID, f.code, buf, &backOpen))
		require.Equal(t, pgtype.Unbounded, backOpen.LowerType)
		require.Equal(t, zd.NewNullDecimal(hi.Trim()), backOpen.Upper)

		mr := pgtype.Multirange[pgtype.Range[zd.Decimal]]{r, open}
		buf, err = m.Encode(pgtype.NummultirangeOID, f.code, mr, nil)
		require.NoError(t, err)
		if f.code == pgtype.TextFormatCode {
			require.Equal(t, "{[-0.001,1.50),(,1.50]}", string(buf))
		}
		var backMR pgtype.Multirange[pgtype.Range[zd.Decimal]]
		require.NoError(t, m.Scan(pgtype.NummultirangeOID, f.code, buf, &backMR))
		require.Len(t, backMR, 2)
		require.Equal(t, lo, backMR[0].Lower)
		require.Equal(t, hi.Trim(), backMR[1].Upper)
	}

	nan, err := plain.Encode(pgtype.NumrangeOID, pgtype.BinaryFormatCode, pgtype.Range[pgtype.Numeric]{
		Lower: pgtype.Numeric{NaN: true, Valid: true}, Upper: pgtype.Numeric{Int: big.NewInt(1), Valid: true},
		LowerType: pgtype.Inclusive, UpperType: pgtype.Exclusive, Valid: true,
	}, nil)
	require.NoError(t, err)
	srcs := map[int16][]byte{pgtype.BinaryFormatCode: nan, pgtype.TextFormatCode: []byte("[NaN,1)")}
	for _, f := range formats {
		var got pgtype.Range[zd.Decimal]
		require.ErrorIs(t, m.Scan(pgtype.NumrangeOID, f.code, srcs[f.code], &got), zd.ErrInvalidFloat, f.name)
	}

	// OID-agnostic contexts: QueryExecModeExec and the simple protocol.
	for _, tc := range []struct {
		v    any
		oid  uint32
		text string
	}{
		{r, pgtype.NumrangeOID, "[-0.001,1.50)"},
		{&r, pgtype.NumrangeOID, "[-0.001,1.50)"},
		{pgtype.Range[zd.StrictSQLDecimal]{Lower: zd.NewStrictSQLDecimal(lo), LowerType: pgtype.Exclusive, UpperType: pgtype.Unbounded, Valid: true}, pgtype.NumrangeOID, "(-0.001,)"},
		{[]pgtype.Range[zd.Decimal]{r}, pgtype.NumrangeArrayOID, `{"[-0.001,1.50)"}`},
		{pgtype.Multirange[pgtype.Range[zd.NullDecimal]]{{Lower: zd.NewNullDecimal(lo), LowerType: pgtype.Inclusive, UpperType: pgtype.Unbounded, Valid: true}}, pgtype.NummultirangeOID, "{[-0.001,)}"},
	} {
		typ, ok := m.TypeForValue(tc.v)
		require.True(t, ok, "%T", tc.v)
		require.Equal(t, tc.oid, typ.OID, "%T", tc.v)
		buf, err := m.Encode(0, pgtype.TextFormatCode, tc.v, nil)
		require.NoError(t, err, "%T", tc.v)
		require.Equal(t, tc.text, string(buf), "simple-protocol argument %T", tc.v)
	}
}
