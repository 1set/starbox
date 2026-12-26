package starbox

import (
	"math/big"
	"testing"

	"github.com/1set/starlet"
	"go.starlark.net/starlark"
)

func TestOutputByteCounterCoverage(t *testing.T) {
	t.Run("add saturation", func(t *testing.T) {
		c := outputByteCounter{limit: ^uint64(0) - 1, total: ^uint64(0) - 2}
		if !c.add(10) {
			t.Fatal("expected saturated overflow to exceed limit")
		}
		if c.total != ^uint64(0) {
			t.Fatalf("want MaxUint64, got %d", c.total)
		}
	})

	t.Run("all scalar and starlark value types", func(t *testing.T) {
		var nilBig *big.Int
		var nilPtr *string
		strVal := "ptr"
		type custom struct{ X int }

		out := starlet.StringAnyMap{
			"a_nil":      nil,
			"b_str":      "abc",
			"c_bytes":    []byte("xy"),
			"d_bool":     true,
			"e_int":      int64(42),
			"f_float":    float64(3.14),
			"g_nil_big":  nilBig,
			"h_big":      big.NewInt(123456),
			"i_sstr":     starlark.String("hello"),
			"j_sbytes":   starlark.Bytes("bin"),
			"k_sval":     starlark.Tuple{starlark.MakeInt(1), starlark.MakeInt(2)},
			"l_arr":      [2]int{1, 2},
			"m_nil_map":  map[string]int(nil),
			"n_nil_ptr":  nilPtr,
			"o_ptr":      &strVal,
			"p_fallback": custom{X: 7},
		}
		got := measureOutputBytes(out, 1<<20)
		if got == 0 || got >= 1<<20 {
			t.Fatalf("unexpected total byte count: %d", got)
		}
	})

	t.Run("cyclic containers terminate cleanly", func(t *testing.T) {
		// Cyclic slice
		cs := make([]interface{}, 1)
		cs[0] = cs

		// Cyclic map
		cm := make(map[string]interface{})
		cm["self"] = cm

		// Cyclic pointer
		type node struct{ Next *node }
		var p interface{}
		p = &p
		_ = node{}

		out := starlet.StringAnyMap{
			"s": cs,
			"m": cm,
			"p": p,
		}
		got := measureOutputBytes(out, 1<<20)
		if got == 0 || got > 1024 {
			t.Fatalf("cyclic structures produced unexpected count: %d", got)
		}
	})

	t.Run("early exit branches", func(t *testing.T) {
		// Key itself exceeds limit
		if got := measureOutputBytes(starlet.StringAnyMap{"longkey": "a"}, 3); got <= 3 {
			t.Fatalf("expected key to exceed limit 3, got %d", got)
		}
		// Slice framing exceeds limit
		if got := measureOutputBytes(starlet.StringAnyMap{"s": []int{1}}, 2); got <= 2 {
			t.Fatalf("expected slice framing to exceed limit 2, got %d", got)
		}
		// Slice element exceeds limit
		if got := measureOutputBytes(starlet.StringAnyMap{"s": []string{"abcdef"}}, 4); got <= 4 {
			t.Fatalf("expected slice element to exceed limit 4, got %d", got)
		}
		// Map framing exceeds limit
		if got := measureOutputBytes(starlet.StringAnyMap{"m": map[string]int{"a": 1}}, 2); got <= 2 {
			t.Fatalf("expected map framing to exceed limit 2, got %d", got)
		}
		// Map key exceeds limit
		if got := measureOutputBytes(starlet.StringAnyMap{"m": map[string]int{"longmapkey": 1}}, 5); got <= 5 {
			t.Fatalf("expected map key to exceed limit 5, got %d", got)
		}
		// Map value exceeds limit
		if got := measureOutputBytes(starlet.StringAnyMap{"m": map[string]string{"k": "longvalue"}}, 5); got <= 5 {
			t.Fatalf("expected map value to exceed limit 5, got %d", got)
		}
	})
}
