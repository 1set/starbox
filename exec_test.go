package starbox_test

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1set/starbox"
	"github.com/1set/starlet"
	"github.com/psanford/memfs"
	"go.starlark.net/starlark"
	"go.starlark.net/starlarkstruct"
	"go.uber.org/zap"
)

func TestCreateAndRun(t *testing.T) {
	b := starbox.New("test")
	out, err := b.Run(hereDoc(`
		s = 'Aloha!'
		print(s)
	`))
	if err != nil {
		t.Error(err)
	}
	if out == nil {
		t.Error("expect not nil, got nil")
	}
	if len(out) != 1 {
		t.Errorf("expect 1, got %d", len(out))
	}
	if es := "Aloha!"; out["s"] != es {
		t.Errorf("expect %q, got %v", es, out["s"])
	}
}

func TestSimpleRun(t *testing.T) {
	b := starbox.New("test")
	out, err := b.Run(`s = "hello world"; print(s)`)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if out["s"] != "hello world" {
		t.Errorf("unexpected output: %v", out)
	}
	s := b.GetSteps()
	t.Logf("steps: %v", s)
	if s == 0 {
		t.Error("expect positive steps, got 0")
	}
	if m := b.GetModuleNames(); len(m) != 0 {
		t.Errorf("unexpected modules: %v", m)
	}
}

func TestEmptyRun(t *testing.T) {
	b := starbox.New("test")
	out, err := b.Run(``)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if len(out) != 0 {
		t.Errorf("unexpected output: %v", out)
	}
	if m := b.GetModuleNames(); len(m) != 0 {
		t.Errorf("unexpected modules: %v", m)
	}
}

func TestEmptyRunFile(t *testing.T) {
	b := starbox.New("test")
	out, err := b.RunFile(`file.star`)
	if err == nil {
		t.Error("expect error, got nil")
	}
	if len(out) != 0 {
		t.Errorf("unexpected output: %v", out)
	}
	if m := b.GetModuleNames(); len(m) != 0 {
		t.Errorf("unexpected modules: %v", m)
	}
}

func TestRunFile(t *testing.T) {
	// prepare file system
	nm := "try.star"
	s := `s = "hello world"; print(s)`
	fs := memfs.New()
	fs.WriteFile(nm, []byte(s), 0644)

	// setup starbox
	b := starbox.New("test")
	b.SetFS(fs)

	// run and check
	out, err := b.RunFile(nm)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if out["s"] != "hello world" {
		t.Errorf("unexpected output: %v", out)
	}
}

func TestRunFile_PrepareError(t *testing.T) {
	// prepare file system
	nm := "try.star"
	s := `s = "hello"`
	fs := memfs.New()
	fs.WriteFile(nm, []byte(s), 0644)

	// setup starbox
	b := starbox.New("test")
	b.SetFS(fs)
	b.AddNamedModules("missing")

	// run and check
	out, err := b.RunFile(nm)
	if err == nil {
		t.Error("expect error, got nil")
	}
	if len(out) != 0 {
		t.Errorf("unexpected output: %v", out)
	}
}

func TestRunFile_ScriptError(t *testing.T) {
	// prepare file system
	nm := "try.star"
	s := `s = "hello`
	fs := memfs.New()
	fs.WriteFile(nm, []byte(s), 0644)

	// setup starbox
	b := starbox.New("test")
	b.SetFS(fs)

	// run and check
	out, err := b.RunFile(nm)
	if err == nil {
		t.Error("expect error, got nil")
	}
	if len(out) != 0 {
		t.Errorf("unexpected output: %v", out)
	}
}

func TestRunTimeout(t *testing.T) {
	// timeout
	b := starbox.New("test")
	b.SetModuleSet(starbox.SafeModuleSet)
	if out, err := b.RunTimeout(`sleep(1.5)`, time.Second); err == nil {
		t.Errorf("expected error but not, output: %v", out)
	}

	// no timeout
	b.Reset()
	if _, err := b.RunTimeout(`sleep(0.2)`, time.Second); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestRunTwice(t *testing.T) {
	b := starbox.New("test")
	out, err := b.Run(`a = 10`)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if out["a"] != int64(10) {
		t.Errorf("unexpected output: %v", out)
	}
	t.Logf("raw machine a: %v", b.GetMachine())

	out, err = b.Run(`b = a << 2`)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if out["b"] != int64(40) {
		t.Errorf("unexpected output: %v", out)
	}
	t.Logf("raw machine b: %v", b.GetMachine())
}

func TestRunTimeoutTwice(t *testing.T) {
	b := starbox.New("test")
	out, err := b.RunTimeout(`a = 10`, time.Second)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if out["a"] != int64(10) {
		t.Errorf("unexpected output: %v", out)
	}

	out, err = b.RunTimeout(`b = a << 2`, time.Second)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if out["b"] != int64(40) {
		t.Errorf("unexpected output: %v", out)
	}
}

func TestRunWithPreviousResult(t *testing.T) {
	b1 := starbox.New("test1")
	out, err := b1.Run(hereDoc(`
		a = 10; b = 20; c = 30

		def mul(*args):
			v = 1
			for a in args:
				v *= a
			return v
	`))
	if err != nil {
		t.Errorf("unexpected error1: %v", err)
	}
	if out["a"] != int64(10) || out["b"] != int64(20) || out["c"] != int64(30) {
		t.Errorf("unexpected output1: %v", out)
	}

	b2 := starbox.New("test2")
	b2.AddKeyValues(out)
	out, err = b2.Run(`d = a + b + c + mul(a, b, c)`)
	if err != nil {
		t.Errorf("unexpected error2: %v", err)
	}
	if out["d"] != int64(6060) {
		t.Errorf("unexpected output2: %v", out)
	}
}

// TestREPL tests the following:
// 1. Create a new Starbox instance.
// 2. Run the REPL.
func TestREPL(t *testing.T) {
	b := starbox.New("test")
	if err := b.REPL(); err != nil {
		t.Error(err)
	}
}

// TestRunInspect tests the following:
// 1. Create a new Starbox instance.
// 2. Run a script that uses the inspect function.
// 3. Check the output.
func TestRunInspect(t *testing.T) {
	b1 := starbox.New("test1")
	out, err := b1.RunInspect(hereDoc(`
		a = 123
		s = invalid(1)
	`))
	if err == nil {
		t.Errorf("expected error but not, output: %v", out)
	}
	t.Logf("output1: %v", out)

	b2 := starbox.New("test2")
	out, err = b2.RunInspect(hereDoc(`
		a = 456
	`))
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	t.Logf("output2: %v", out)
}

func TestRunInspectIf(t *testing.T) {
	var (
		yesFunc = func(starlet.StringAnyMap, error) bool {
			return true
		}
		noFunc = func(starlet.StringAnyMap, error) bool {
			return false
		}
	)

	{
		b := starbox.New("test1")
		out, err := b.RunInspectIf(hereDoc(`
		a = 123
		if a == 123:
			print("hello")
	`), noFunc)
		if err != nil {
			t.Errorf("unexpected error1: %v", err)
		}
		t.Logf("output1: %v", out)
	}

	{
		b := starbox.New("test2")
		out, err := b.RunInspectIf(hereDoc(`a = 456`), yesFunc)
		if err != nil {
			t.Errorf("unexpected error2: %v", err)
		}
		t.Logf("output2: %v", out)
	}

	{
		b := starbox.New("test3")
		out, err := b.RunInspect(hereDoc(`
			a = 789
			s = invalid(3)
		`))
		if err == nil {
			t.Errorf("expected error but not, output3: %v", out)
		}
		t.Logf("output3: %v", out)
	}
}

func TestCallStarFunc(t *testing.T) {
	tests := []struct {
		name     string
		genBox   func() *starbox.Starbox
		callName string
		callArgs []interface{}
		wantErr  bool
		expected interface{}
	}{
		{
			name: "no box",
			genBox: func() *starbox.Starbox {
				return nil
			},
			callName: "aloha",
			callArgs: nil,
			wantErr:  true,
		},
		{
			name: "not load",
			genBox: func() *starbox.Starbox {
				box := starbox.New("test")
				box.AddModuleScript("hello", hereDoc(`
					def aloha():
						return "Aloha!"
				`))
				return box
			},
			callName: "hello.aloha",
			callArgs: nil,
			wantErr:  true,
		},
		{
			name: "no load leak",
			genBox: func() *starbox.Starbox {
				box := starbox.New("test")
				box.AddModuleScript("hello", hereDoc(`
					def aloha():
						return "Aloha!"
				`))
				_, _ = box.Run(``)
				return box
			},
			callName: "hello.aloha",
			callArgs: nil,
			wantErr:  true,
		},
		{
			name: "simple",
			genBox: func() *starbox.Starbox {
				box := starbox.New("test")
				_, err := box.Run(hereDoc(`
					def aloha():
						return "Aloha!"
				`))
				if err != nil {
					t.Errorf("unexpected error while building box: %v", err)
				}
				return box
			},
			callName: "aloha",
			callArgs: nil,
			expected: "Aloha!",
		},
		{
			name: "simple empty args",
			genBox: func() *starbox.Starbox {
				box := starbox.New("test")
				_, err := box.Run(hereDoc(`
					def aloha():
						return "Aloha!"
				`))
				if err != nil {
					t.Errorf("unexpected error while building box: %v", err)
				}
				return box
			},
			callName: "aloha",
			callArgs: []interface{}{},
			expected: "Aloha!",
		},
		{
			name: "no name",
			genBox: func() *starbox.Starbox {
				box := starbox.New("test")
				_, err := box.Run(hereDoc(`
					def aloha():
						return "Aloha!"
				`))
				if err != nil {
					t.Errorf("unexpected error while building box: %v", err)
				}
				return box
			},
			callName: "",
			callArgs: nil,
			wantErr:  true,
		},
		{
			name: "wrong name",
			genBox: func() *starbox.Starbox {
				box := starbox.New("test")
				_, err := box.Run(hereDoc(`
					def aloha():
						return "Aloha!"
				`))
				if err != nil {
					t.Errorf("unexpected error while building box: %v", err)
				}
				return box
			},
			callName: "sunny",
			callArgs: nil,
			wantErr:  true,
		},
		{
			name: "extra args",
			genBox: func() *starbox.Starbox {
				box := starbox.New("test")
				_, err := box.Run(hereDoc(`
					def aloha():
						return "Aloha!"
				`))
				if err != nil {
					t.Errorf("unexpected error while building box: %v", err)
				}
				return box
			},
			callName: "aloha",
			callArgs: []interface{}{100},
			wantErr:  true,
		},
		{
			name: "not callable",
			genBox: func() *starbox.Starbox {
				box := starbox.New("test")
				_, err := box.Run(hereDoc(`
					def aloha():
						return "Aloha!"
					ahuihou = 999
				`))
				if err != nil {
					t.Errorf("unexpected error while building box: %v", err)
				}
				return box
			},
			callName: "ahuihou",
			callArgs: nil,
			wantErr:  true,
		},
		{
			name: "runtime error before",
			genBox: func() *starbox.Starbox {
				box := starbox.New("test")
				_, err := box.Run(hereDoc(`
					run_error += 1
					def aloha():
						return "Aloha!"
				`))
				if err == nil {
					t.Errorf("expected error but not")
				}
				return box
			},
			callName: "aloha",
			callArgs: nil,
			wantErr:  true,
		},
		{
			name: "runtime error after",
			genBox: func() *starbox.Starbox {
				box := starbox.New("test")
				_, err := box.Run(hereDoc(`
					def aloha():
						return "Aloha!"
					run_error += 1
				`))
				if err == nil {
					t.Errorf("expected error but not")
				}
				return box
			},
			callName: "aloha",
			callArgs: nil,
			expected: "Aloha!",
		},
		{
			name: "build twice",
			genBox: func() *starbox.Starbox {
				box := starbox.New("test")
				ss := []string{
					hereDoc(`
						def aloha():
							return "Hello"
					`),
					hereDoc(`
						def aloha():
							return "Aloha!"
					`),
				}
				for _, s := range ss {
					_, err := box.Run(s)
					if err != nil {
						t.Errorf("unexpected error while building box: %v", err)
					}
				}
				return box
			},
			callName: "aloha",
			callArgs: nil,
			expected: "Aloha!",
		},
		{
			name: "redirect go func",
			genBox: func() *starbox.Starbox {
				box := starbox.New("test")
				box.AddKeyValue("func", func() string {
					return "Mahalo~"
				})
				_, err := box.Run(hereDoc(`
					aloha = func
				`))
				if err != nil {
					t.Errorf("unexpected error while building box: %v", err)
				}
				return box
			},
			callName: "aloha",
			callArgs: nil,
			expected: "Mahalo~",
		},
		{
			name: "params: in",
			genBox: func() *starbox.Starbox {
				box := starbox.New("test")
				_, err := box.Run(hereDoc(`
					def calc(a, b):
						return a * b
				`))
				if err != nil {
					t.Errorf("unexpected error while building box: %v", err)
				}
				return box
			},
			callName: "calc",
			callArgs: []interface{}{0.5, 10},
			expected: float64(5),
		},
		{
			name: "params: out",
			genBox: func() *starbox.Starbox {
				box := starbox.New("test")
				_, err := box.Run(hereDoc(`
					def calc(a, b):
						return b, a, 2
				`))
				if err != nil {
					t.Errorf("unexpected error while building box: %v", err)
				}
				return box
			},
			callName: "calc",
			callArgs: []interface{}{1, 0},
			expected: []interface{}{int64(0), int64(1), int64(2)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			box := tt.genBox()
			got, err := box.CallStarlarkFunc(tt.callName, tt.callArgs...)
			if (err != nil) != tt.wantErr {
				t.Errorf("CallStarlarkFunc() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.expected) {
				t.Errorf("CallStarlarkFunc() wrong value, got = %v (%T), want %v (%T)", got, got, tt.expected, tt.expected)
				return
			}
			t.Logf("CallStarlarkFunc(%s) = (%v, %v)", tt.callName, got, err)
		})
	}
}

func TestSetAddRunPanic(t *testing.T) {
	getBox := func(t *testing.T) *starbox.Starbox {
		b := starbox.New("test")
		out, err := b.Run(`s = "hello world"`)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
		if out["s"] != "hello world" {
			t.Errorf("unexpected output: %v", out)
		}
		logger, err := zap.NewDevelopment()
		if err != nil {
			t.Errorf("unexpected error for zap: %v", err)
		}
		starbox.SetLog(logger.Sugar())
		return b
	}

	tests := []struct {
		name string
		fn   func(b *starbox.Starbox)
	}{
		{
			name: "set logger",
			fn: func(b *starbox.Starbox) {
				b.SetLogger(nil)
			},
		},
		{
			name: "set struct",
			fn: func(b *starbox.Starbox) {
				b.SetStructTag("json")
			},
		},
		{
			name: "set printf",
			fn: func(b *starbox.Starbox) {
				b.SetPrintFunc(func(thread *starlark.Thread, msg string) {
					t.Logf("printf: %s", msg)
				})
			},
		},
		{
			name: "set fs",
			fn: func(b *starbox.Starbox) {
				b.SetFS(nil)
			},
		},
		{
			name: "set module set",
			fn: func(b *starbox.Starbox) {
				b.SetModuleSet(starbox.SafeModuleSet)
			},
		},
		{
			name: "add key value",
			fn: func(b *starbox.Starbox) {
				b.AddKeyValue("a", 1)
			},
		},
		{
			name: "add key starlark value",
			fn: func(b *starbox.Starbox) {
				b.AddKeyStarlarkValue("a", starlark.MakeInt(100))
			},
		},
		{
			name: "add key values",
			fn: func(b *starbox.Starbox) {
				b.AddKeyValues(starlet.StringAnyMap{
					"a": 1,
					"b": 2,
				})
			},
		},
		{
			name: "add starlark values",
			fn: func(b *starbox.Starbox) {
				b.AddStarlarkValues(starlark.StringDict{
					"a": starlark.MakeInt(1),
					"b": starlark.MakeInt(2),
				})
			},
		},
		{
			name: "add builtin",
			fn: func(b *starbox.Starbox) {
				b.AddBuiltin("a", func(thread *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
					return starlark.String("aloha"), nil
				})
			},
		},
		{
			name: "add named module",
			fn: func(b *starbox.Starbox) {
				b.AddNamedModules("base64")
			},
		},
		{
			name: "add module loader",
			fn: func(b *starbox.Starbox) {
				b.AddModuleLoader("mine", func() (starlark.StringDict, error) {
					return starlark.StringDict{
						"shift": starlark.NewBuiltin("shift", func(thread *starlark.Thread, bt *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
							var a, b int64
							if err := starlark.UnpackArgs(bt.Name(), args, kwargs, "a", &a, "b", &b); err != nil {
								return nil, err
							}
							return starlark.MakeInt64(a << b).Add(starlark.MakeInt(5)), nil
						}),
						"num": starlark.MakeInt(100),
					}, nil
				})
			},
		},
		{
			name: "add module data",
			fn: func(b *starbox.Starbox) {
				b.AddModuleData("data", starlark.StringDict{
					"a": starlark.MakeInt(10),
					"b": starlark.MakeInt(20),
					"c": starlark.MakeInt(300),
				})
			},
		},
		{
			name: "add module functions",
			fn: func(b *starbox.Starbox) {
				b.AddModuleFunctions("func", starbox.FuncMap{
					"noop": func(thread *starlark.Thread, bt *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
						return starlark.None, nil
					},
				})
			},
		},
		{
			name: "add struct data",
			fn: func(b *starbox.Starbox) {
				b.AddStructData("data", starlark.StringDict{
					"A": starlark.MakeInt(10),
					"B": starlark.MakeInt(20),
					"C": starlark.MakeInt(300),
				})
			},
		},
		{
			name: "add struct functions",
			fn: func(b *starbox.Starbox) {
				b.AddStructFunctions("func", starbox.FuncMap{
					"noop": func(thread *starlark.Thread, bt *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
						return starlark.None, nil
					},
				})
			},
		},
		{
			name: "add module script",
			fn: func(b *starbox.Starbox) {
				b.AddModuleScript("data", hereDoc(`
					a = 10
					b = 20
					c = 300
				`))
			},
		},
		{
			name: "add module script using module",
			fn: func(b *starbox.Starbox) {
				b.AddNamedModules("base64")
				b.AddModuleScript("data", hereDoc(`
					load("base64", "encode")
					a = encode("hello world")
					print(a, base64.encode("Aloha!"))
				`))
			},
		},
		{
			name: "add http context",
			fn: func(b *starbox.Starbox) {
				b.AddHTTPContext(nil)
			},
		},
		{
			name: "create memory",
			fn: func(b *starbox.Starbox) {
				b.CreateMemory("test1")
			},
		},
		{
			name: "attach memory",
			fn: func(b *starbox.Starbox) {
				m := starbox.NewMemory()
				b.AttachMemory("test2", m)
			},
		},
		{
			name: "set cache provider",
			fn: func(b *starbox.Starbox) {
				b.SetScriptCache(nil)
			},
		},
		{
			name: "set module provider",
			fn: func(b *starbox.Starbox) {
				b.SetDynamicModuleLoader(nil)
			},
		},
		{
			name: "add result builtin",
			fn: func(b *starbox.Starbox) {
				b.AddResultBuiltin("output")
			},
		},
		{
			name: "set max execution steps",
			fn: func(b *starbox.Starbox) {
				b.SetMaxExecutionSteps(1000)
			},
		},
		{
			name: "set max output entries",
			fn: func(b *starbox.Starbox) {
				b.SetMaxOutputEntries(10)
			},
		},
		{
			name: "set max output bytes",
			fn: func(b *starbox.Starbox) {
				b.SetMaxOutputBytes(1024)
			},
		},
		{
			name: "enable console capture",
			fn: func(b *starbox.Starbox) {
				b.EnableConsoleCapture()
			},
		},
	}

	for _, tt := range tests {
		t.Run("before_"+tt.name, func(t *testing.T) {
			b := starbox.New("test")
			_, err := b.Run(`z = 123`)
			if err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}

	for _, tt := range tests {
		t.Run("after_"+tt.name, func(t *testing.T) {
			box := getBox(t)
			defer func() {
				if r := recover(); r == nil {
					t.Errorf("expected panic but not")
				}
			}()
			tt.fn(box)
		})
	}

	// Under the default (Nop) logger the SAME post-execution setters must be
	// silently rejected (fail-closed), not panic: deniedAfterExec's DPanic is a
	// no-op there, so it returns true and each setter bails at its guard without
	// applying. This exercises every setter's guard-return branch — the dev-logger
	// pass above panics INSIDE the guard, so it never reaches the setter's return.
	for _, tt := range tests {
		t.Run("ignored_"+tt.name, func(t *testing.T) {
			b := starbox.New("test")
			if _, err := b.Run(`z = 123`); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			starbox.SetLog(zap.NewNop().Sugar()) // silent default logger: no panic
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("expected silent no-op, got panic: %v", r)
				}
			}()
			tt.fn(b)
		})
	}
}

func TestSetterAfterExecIsFailClosed(t *testing.T) {
	// Under the default (Nop) logger the after-execution guard's DPanic neither
	// panics nor logs, so before the fix a post-execution setter silently
	// applied its change. It must instead be rejected (fail-closed): here a
	// post-execution SetMaxOutputEntries(1) is ignored, so a later 3-entry run
	// still succeeds instead of tripping the output limit that a fail-open apply
	// would have installed.
	starbox.SetLog(zap.NewNop().Sugar()) // ensure the silent default logger
	b := starbox.New("fail-closed")
	b.SetPrintFunc(noopPrint)
	if _, err := b.Run(`a = 1`); err != nil {
		t.Fatalf("first run: %v", err)
	}
	b.SetMaxOutputEntries(1) // after execution -> must be ignored, not applied
	out, err := b.Run("x = 1\ny = 2\nz = 3")
	if err != nil {
		t.Fatalf("post-exec SetMaxOutputEntries was wrongly applied (fail-open): %v", err)
	}
	if len(out) < 3 {
		t.Fatalf("expected at least 3 outputs, got %v", out)
	}

	b2 := starbox.New("fail-closed-bytes")
	b2.SetPrintFunc(noopPrint)
	if _, err := b2.Run(`a = "ok"`); err != nil {
		t.Fatalf("first run: %v", err)
	}
	b2.SetMaxOutputBytes(1) // after execution -> must be ignored, not applied
	out2, err := b2.Run(`s = "hello world"`)
	if err != nil {
		t.Fatalf("post-exec SetMaxOutputBytes was wrongly applied (fail-open): %v", err)
	}
	if out2["s"] != "hello world" {
		t.Fatalf("expected s=hello world, got %v", out2)
	}
}

func TestOutputBytesLimit(t *testing.T) {
	t.Run("exact boundary and over limit", func(t *testing.T) {
		// Key "s" (1 byte) + value "hello" (5 bytes) = 6 bytes.
		b := starbox.New("bytes-exact")
		b.SetPrintFunc(noopPrint)
		b.SetMaxOutputBytes(6)
		out, err := b.Run(`s = "hello"`)
		if err != nil {
			t.Fatalf("exact byte limit should pass: %v", err)
		}
		if out["s"] != "hello" {
			t.Fatalf("want s=hello, got %v", out["s"])
		}

		b2 := starbox.New("bytes-over")
		b2.SetPrintFunc(noopPrint)
		b2.SetMaxOutputBytes(5)
		out, err = b2.Run(`s = "hello"`)
		if err == nil {
			t.Fatalf("expected OutputBytesLimitExceededError, got nil (out=%v)", out)
		}
		if out != nil {
			t.Errorf("oversized result must be withheld, got %v", out)
		}
		var oe starbox.OutputBytesLimitExceededError
		if !errors.As(err, &oe) {
			t.Fatalf("want OutputBytesLimitExceededError, got %T: %v", err, err)
		}
		if oe.Limit != 5 || oe.Bytes != 6 {
			t.Errorf("got Limit=%d Bytes=%d, want Limit=5 Bytes=6", oe.Limit, oe.Bytes)
		}
		if !strings.Contains(err.Error(), "byte limit") {
			t.Errorf("error message = %q, want mention of byte limit", err.Error())
		}
	})

	t.Run("zero means unlimited", func(t *testing.T) {
		b := starbox.New("bytes-unlimited")
		b.SetPrintFunc(noopPrint)
		b.SetMaxOutputBytes(0)
		out, err := b.Run(`s = "x" * 1024`)
		if err != nil || len(out["s"].(string)) != 1024 {
			t.Fatalf("unlimited run failed: err=%v out=%v", err, out)
		}
	})

	t.Run("enforced across execution entry points", func(t *testing.T) {
		script := `s = "0123456789"`
		assertExceeded := func(t *testing.T, out starlet.StringAnyMap, err error) {
			t.Helper()
			var oe starbox.OutputBytesLimitExceededError
			if !errors.As(err, &oe) || out != nil {
				t.Fatalf("want withheld OutputBytesLimitExceededError, got out=%v err=%v", out, err)
			}
		}

		// RunFile
		fs := memfs.New()
		_ = fs.WriteFile("big.star", []byte(script), 0644)
		bf := starbox.New("bytes-file")
		bf.SetPrintFunc(noopPrint)
		bf.SetFS(fs)
		bf.SetMaxOutputBytes(4)
		out, err := bf.RunFile("big.star")
		assertExceeded(t, out, err)

		// RunTimeout
		bt := starbox.New("bytes-timeout")
		bt.SetPrintFunc(noopPrint)
		bt.SetMaxOutputBytes(4)
		out, err = bt.RunTimeout(script, time.Second)
		assertExceeded(t, out, err)

		// RunInspect
		bi := starbox.New("bytes-inspect")
		bi.SetPrintFunc(noopPrint)
		bi.SetMaxOutputBytes(4)
		out, err = bi.RunInspect(script)
		assertExceeded(t, out, err)

		// RunInspectIf
		bif := starbox.New("bytes-inspect-if")
		bif.SetPrintFunc(noopPrint)
		bif.SetMaxOutputBytes(4)
		out, err = bif.RunInspectIf(script, func(starlet.StringAnyMap, error) bool { return false })
		assertExceeded(t, out, err)

		// RunnerConfig.Execute
		br := starbox.New("bytes-runner")
		br.SetPrintFunc(noopPrint)
		br.SetMaxOutputBytes(4)
		out, err = br.CreateRunConfig().Script(script).Execute()
		assertExceeded(t, out, err)
	})

	t.Run("survives Reset", func(t *testing.T) {
		b := starbox.New("bytes-reset")
		b.SetPrintFunc(noopPrint)
		b.SetMaxOutputBytes(5)
		var oe starbox.OutputBytesLimitExceededError
		if _, err := b.Run(`s = "123456"`); !errors.As(err, &oe) {
			t.Fatalf("first run: want OutputBytesLimitExceededError, got %v", err)
		}
		b.Reset()
		if _, err := b.Run(`s = "123456"`); !errors.As(err, &oe) {
			t.Fatalf("after Reset: byte limit was dropped, got %v", err)
		}
	})

	t.Run("entry limit takes precedence when both exceeded", func(t *testing.T) {
		b := starbox.New("bytes-precedence")
		b.SetPrintFunc(noopPrint)
		b.SetMaxOutputEntries(1)
		b.SetMaxOutputBytes(4)
		_, err := b.Run("a = '123456'\nb = '123456'")
		var entryErr starbox.OutputLimitExceededError
		if !errors.As(err, &entryErr) {
			t.Fatalf("want OutputLimitExceededError first, got %T: %v", err, err)
		}
	})

	t.Run("nested structures and big ints and raw starlark output", func(t *testing.T) {
		// Nested dict + list + big int
		b := starbox.New("bytes-nested")
		b.SetPrintFunc(noopPrint)
		b.SetMaxOutputBytes(64)
		_, err := b.Run(hereDoc(`
			big = 1 << 300
			nested = {"k": ["a" * 30, "b" * 30], "n": big}
		`))
		var oe starbox.OutputBytesLimitExceededError
		if !errors.As(err, &oe) {
			t.Fatalf("nested payload should exceed byte limit, got %v", err)
		}

		// Exponentially shared Starlark list (billion-laughs style DAG) stops early
		b2 := starbox.New("bytes-dag")
		b2.SetPrintFunc(noopPrint)
		b2.SetMaxOutputBytes(128)
		_, err = b2.Run(hereDoc(`
			x = ["payload"]
			x = [x, x]
			x = [x, x]
			x = [x, x]
			x = [x, x]
			x = [x, x]
		`))
		if !errors.As(err, &oe) {
			t.Fatalf("shared list payload should exceed byte limit, got %v", err)
		}

		// Raw Starlark output (output conversion disabled)
		b3 := starbox.New("bytes-raw")
		b3.SetPrintFunc(noopPrint)
		b3.GetMachine().SetOutputConversionEnabled(false)
		b3.SetMaxOutputBytes(10)
		_, err = b3.Run(`s = "0123456789abcdef"`)
		if !errors.As(err, &oe) {
			t.Fatalf("raw starlark string should exceed byte limit, got %v", err)
		}
	})
}

func TestSetAddPrepareError(t *testing.T) {
	tests := []struct {
		name string
		fn   func(b *starbox.Starbox)
	}{
		{
			name: "set invalid module set",
			fn: func(b *starbox.Starbox) {
				b.SetModuleSet("missing")
			},
		},
		{
			name: "add empty named module",
			fn: func(b *starbox.Starbox) {
				b.AddNamedModules("")
			},
		},
		{
			name: "add invalid named module",
			fn: func(b *starbox.Starbox) {
				b.AddNamedModules("dont_exist")
			},
		},
		{
			name: "add invalid module script",
			fn: func(b *starbox.Starbox) {
				b.AddModuleScript("///", hereDoc(`
					a = 10
					b = 20
					c = 300
				`))
			},
		},
	}
	// matrix of run functions
	for _, tt := range tests {
		t.Run("normal_"+tt.name, func(t *testing.T) {
			b := starbox.New("test")
			tt.fn(b)
			if out, err := b.Run(`z = 123`); err == nil {
				t.Errorf("expected error but not, output: %v", out)
			}
		})
	}
	for _, tt := range tests {
		t.Run("timeout_"+tt.name, func(t *testing.T) {
			b := starbox.New("test")
			tt.fn(b)
			if out, err := b.RunTimeout(`z = 123`, time.Second); err == nil {
				t.Errorf("expected error but not, output: %v", out)
			}
		})
	}
	for _, tt := range tests {
		t.Run("repl_"+tt.name, func(t *testing.T) {
			b := starbox.New("test")
			tt.fn(b)
			if err := b.REPL(); err == nil {
				t.Errorf("expected error but not")
			}
		})
	}
	for _, tt := range tests {
		t.Run("inspect_"+tt.name, func(t *testing.T) {
			b := starbox.New("test")
			tt.fn(b)
			if out, err := b.RunInspect(`z = 123`); err == nil {
				t.Errorf("expected error but not, output: %v", out)
			}
		})
	}
	for _, tt := range tests {
		t.Run("inspect_if_"+tt.name, func(t *testing.T) {
			b := starbox.New("test")
			tt.fn(b)
			if out, err := b.RunInspectIf(`z = 123`, func(starlet.StringAnyMap, error) bool { return true }); err == nil {
				t.Errorf("expected error but not, output: %v", out)
			}
		})
	}
}

// TestNestedScriptModule covers BOX-12 (STAR-14): a module script whose name
// contains a directory (e.g. "lib/util.star") is materialized into the virtual
// filesystem with its parent directories created first, so it can be load()ed
// by its nested path. Before the fix, prepareEnv wrote a flat path and memfs
// WriteFile failed because the intermediate directory did not exist.
func TestNestedScriptModule(t *testing.T) {
	t.Run("single level", func(t *testing.T) {
		b := starbox.New("nested")
		b.SetPrintFunc(noopPrint)
		b.AddModuleScript("lib/util", hereDoc(`
			def double(x):
				return x * 2
			answer = 42
		`))
		out, err := b.Run(hereDoc(`
			load("lib/util.star", "double", "answer")
			a = double(answer)
		`))
		if err != nil {
			t.Fatalf("nested script module should load: %v", err)
		}
		if es := int64(84); out["a"] != es {
			t.Errorf("expect a=%d, got %v", es, out["a"])
		}
	})

	t.Run("deep level", func(t *testing.T) {
		b := starbox.New("nested")
		b.SetPrintFunc(noopPrint)
		b.AddModuleScript("a/b/c/deep.star", hereDoc(`
			value = "found"
		`))
		out, err := b.Run(hereDoc(`
			load("a/b/c/deep.star", "value")
			v = value
		`))
		if err != nil {
			t.Fatalf("deeply nested script module should load: %v", err)
		}
		if es := "found"; out["v"] != es {
			t.Errorf("expect v=%q, got %v", es, out["v"])
		}
	})

	t.Run("sibling modules share directory", func(t *testing.T) {
		// two modules under the same directory must both materialize: MkdirAll
		// is idempotent, so the second WriteFile reuses the created directory.
		b := starbox.New("nested")
		b.SetPrintFunc(noopPrint)
		b.AddModuleScript("pkg/one", hereDoc(`x = 1`))
		b.AddModuleScript("pkg/two", hereDoc(`y = 2`))
		out, err := b.Run(hereDoc(`
			load("pkg/one.star", "x")
			load("pkg/two.star", "y")
			s = x + y
		`))
		if err != nil {
			t.Fatalf("sibling nested modules should load: %v", err)
		}
		if es := int64(3); out["s"] != es {
			t.Errorf("expect s=%d, got %v", es, out["s"])
		}
	})

	t.Run("directory collides with existing file", func(t *testing.T) {
		// "conflict" writes file "conflict.star"; "conflict.star/sub" then needs
		// MkdirAll("conflict.star"), which fails because that path is already a
		// file. Sorted materialization makes this deterministic - "conflict.star"
		// is written before "conflict.star/sub.star" is processed.
		b := starbox.New("nested")
		b.SetPrintFunc(noopPrint)
		b.AddModuleScript("conflict", hereDoc(`x = 1`))
		b.AddModuleScript("conflict.star/sub", hereDoc(`y = 2`))
		if _, err := b.Run(`z = 1`); err == nil {
			t.Error("expected error when a module directory collides with an existing module file")
		}
	})
}

func TestSetAddRunError(t *testing.T) {
	tests := []struct {
		name string
		fn   func(b *starbox.Starbox)
	}{
		{
			name: "add invalid key value",
			fn: func(b *starbox.Starbox) {
				b.AddKeyValue("abc", make(chan int))
			},
		},
	}
	// matrix of run functions w/o pure repl
	for _, tt := range tests {
		t.Run("normal_"+tt.name, func(t *testing.T) {
			b := starbox.New("test")
			tt.fn(b)
			if out, err := b.Run(`z = 123`); err == nil {
				t.Errorf("expected error but not, output: %v", out)
			}
		})
	}
	for _, tt := range tests {
		t.Run("timeout_"+tt.name, func(t *testing.T) {
			b := starbox.New("test")
			tt.fn(b)
			if out, err := b.RunTimeout(`z = 123`, time.Second); err == nil {
				t.Errorf("expected error but not, output: %v", out)
			}
		})
	}
	for _, tt := range tests {
		t.Run("inspect_"+tt.name, func(t *testing.T) {
			b := starbox.New("test")
			tt.fn(b)
			if out, err := b.RunInspect(`z = 123`); err == nil {
				t.Errorf("expected error but not, output: %v", out)
			}
		})
	}
	for _, tt := range tests {
		t.Run("inspect_if_"+tt.name, func(t *testing.T) {
			b := starbox.New("test")
			tt.fn(b)
			if out, err := b.RunInspectIf(`z = 123`, func(starlet.StringAnyMap, error) bool { return true }); err == nil {
				t.Errorf("expected error but not, output: %v", out)
			}
		})
	}
}

func TestOverrideKeyValue(t *testing.T) {
	b := starbox.New("test")
	b.AddKeyValue("a", 1)
	b.AddKeyValue("a", 20)
	b.AddKeyStarlarkValue("a", starlark.MakeInt(300))
	out, err := b.Run(`res = a`)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if out["res"] != int64(300) {
		t.Errorf("unexpected output: %v", out)
	}
}

func TestOverrideKeyValues(t *testing.T) {
	b := starbox.New("test")
	b.AddKeyValues(starlet.StringAnyMap{
		"a": 1,
		"b": 2,
	})
	b.AddKeyValues(starlet.StringAnyMap{
		"a": 10,
		"b": 20,
	})
	b.AddKeyValues(starlet.StringAnyMap{
		"a": 100,
		"b": 200,
	})
	out, err := b.Run(`res = a + b`)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if out["res"] != int64(300) {
		t.Errorf("unexpected output: %v", out)
	}
}

func TestOverrideBuiltin(t *testing.T) {
	b := starbox.New("test")
	b.AddBuiltin("a", func(thread *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		return starlark.String("aloha"), nil
	})
	b.AddBuiltin("a", func(thread *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
		return starlark.String("hello"), nil
	})
	out, err := b.Run(`res = a()`)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if out["res"] != "hello" {
		t.Errorf("unexpected output: %v", out)
	}
}

func TestOverrideModuleLoader(t *testing.T) {
	b := starbox.New("test")
	b.AddModuleLoader("mine", func() (starlark.StringDict, error) {
		return starlark.StringDict{
			"shift": starlark.NewBuiltin("shift", func(thread *starlark.Thread, bt *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
				var a, b int64
				if err := starlark.UnpackArgs(bt.Name(), args, kwargs, "a", &a, "b", &b); err != nil {
					return nil, err
				}
				return starlark.MakeInt64(a << b).Add(starlark.MakeInt(5)), nil
			}),
			"num": starlark.MakeInt(100),
		}, nil
	})
	b.AddModuleLoader("mine", func() (starlark.StringDict, error) {
		return starlark.StringDict{
			"shift": starlark.NewBuiltin("shift", func(thread *starlark.Thread, bt *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
				var a, b int64
				if err := starlark.UnpackArgs(bt.Name(), args, kwargs, "a", &a, "b", &b); err != nil {
					return nil, err
				}
				return starlark.MakeInt64(a << b).Add(starlark.MakeInt(10)), nil
			}),
			"num": starlark.MakeInt(200),
		}, nil
	})
	out, err := b.Run(`res = shift(10, 2)`)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if out["res"] != int64(50) {
		t.Errorf("unexpected output: %v", out)
	}
}

func TestOverrideModuleData(t *testing.T) {
	b := starbox.New("test")
	b.AddModuleData("data", starlark.StringDict{
		"a": starlark.MakeInt(10),
		"b": starlark.MakeInt(20),
		"c": starlark.MakeInt(300),
	})
	b.AddModuleData("data", starlark.StringDict{
		"a": starlark.MakeInt(100),
		"b": starlark.MakeInt(200),
		"c": starlark.MakeInt(3000),
	})
	out, err := b.Run(`res = data.a + data.b + data.c`)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if out["res"] != int64(3300) {
		t.Errorf("unexpected output: %v", out)
	}
}

func TestOverrideModuleScript(t *testing.T) {
	b := starbox.New("test")
	b.AddModuleScript("data", hereDoc(`
		a = 10
		b = 20
		c = 300
	`))
	b.AddModuleScript("data", hereDoc(`
		a = 100
		b = 200
		c = 3000
	`))
	out, err := b.Run(`load("data", "a", "b", "c"); res = a + b + c`)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if out["res"] != int64(3300) {
		t.Errorf("unexpected output: %v", out)
	}
}

// TestConflictGlobalModule tests if the global variable is overridden by the module data.
// Since the extra variables in Starlet are not set, the module data will override the global variable, and there's no way to override the module data.
func TestConflictGlobalModule(t *testing.T) {
	b := starbox.New("test")
	b.AddNamedModules("go_idiomatic")
	b.AddKeyValues(starlet.StringAnyMap{
		"bin": 1024,
		"hex": "0x400",
	})
	// check if the module is loaded and the member is overridden
	out, err := b.Run(hereDoc(`
		print(type(bin), type(hex), type(sum))
		# res = sum([bin, 10]); x = hex + " " + str(bin)
		x = bin(10) + " " + hex(2048)
	`))
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if es := `0b1010 0x800`; out["x"] != es {
		t.Errorf("unexpected output: %v", out)
	}
}

func TestConflictModuleMemberLoader(t *testing.T) {
	name := "go_idiomatic"
	b := starbox.New("test")
	b.AddNamedModules(name)
	b.AddModuleLoader(name, func() (starlark.StringDict, error) {
		return starlark.StringDict{
			"sum": starlark.MakeInt(1024),
		}, nil
	})
	// check if the module is loaded and the member is overridden
	out, err := b.Run(`res = length(bin(1024))`)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if out["res"] != int64(13) {
		t.Errorf("unexpected output: %v", out)
	}
}

func TestConflictModuleStructLoader(t *testing.T) {
	name := "base64"
	b := starbox.New("test")
	b.AddNamedModules(name)
	b.AddModuleData(name, starlark.StringDict{
		"shift": starlark.NewBuiltin("shift", func(thread *starlark.Thread, bt *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
			var a, b int64
			if err := starlark.UnpackArgs(bt.Name(), args, kwargs, "a", &a, "b", &b); err != nil {
				return nil, err
			}
			return starlark.MakeInt64(a << b).Add(starlark.MakeInt(5)), nil
		}),
		"num": starlark.MakeInt(100),
	})
	b.AddModuleLoader(name, func() (starlark.StringDict, error) {
		return starlark.StringDict{
			name: &starlarkstruct.Module{
				Name: name,
				Members: starlark.StringDict{
					"shift": starlark.NewBuiltin("shift", func(thread *starlark.Thread, bt *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
						var a, b int64
						if err := starlark.UnpackArgs(bt.Name(), args, kwargs, "a", &a, "b", &b); err != nil {
							return nil, err
						}
						return starlark.MakeInt64(a << b).Add(starlark.MakeInt(5)), nil
					}),
					"num": starlark.MakeInt(100),
				},
			},
			"num": starlark.MakeInt(1000),
		}, nil
	})
	// check if the module is loaded
	out, err := b.Run(`res = len(base64.encode("123")); print(dir(base64))`)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if out["res"] != int64(4) {
		t.Errorf("unexpected output: %v", out)
	}
}

func TestModuleLoaderOnce(t *testing.T) {
	name := "mine"
	b := starbox.New("test")
	loadCnt := 0
	loadFunc := func() (starlark.StringDict, error) {
		loadCnt++
		return starlark.StringDict{
			"num": starlark.MakeInt(loadCnt * 100),
		}, nil
	}
	// actually twice --- once for preload, once for lazyload
	b.AddModuleLoader(name, loadFunc)
	b.AddModuleLoader(name, loadFunc)
	b.AddModuleLoader(name, loadFunc)
	out, err := b.Run(hereDoc(`
		r1 = num+1
		load("mine", "num")
		load("mine", "num")
		r2 = num+2
	`))
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if out["r1"] != int64(101) {
		t.Errorf("unexpected output r1: %v", out)
	}
	if out["r2"] != int64(202) {
		t.Errorf("unexpected output r2: %v", out)
	}
	if loadCnt != 2 {
		t.Errorf("unexpected load count: %d", loadCnt)
	}
}

func TestAddHTTPContext_Nil(t *testing.T) {
	b := starbox.New("test")
	b.AddHTTPContext(nil)
	out, err := b.Run(`res = request; resp = type(response)`)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if out["res"] != nil {
		t.Errorf("unexpected output: %v", out)
	}
	if out["resp"] != "struct" {
		t.Errorf("unexpected output: %v", out)
	}
}

func TestAddHTTPContext(t *testing.T) {
	b := starbox.New("test")
	req, _ := http.NewRequest("GET", "https://localhost", nil)
	b.AddHTTPContext(req)
	out, err := b.Run(`res = request.body; resp = type(response)`)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if out["res"] != "" {
		t.Errorf("unexpected output: %v", out)
	}
	if out["resp"] != "struct" {
		t.Errorf("unexpected output: %v", out)
	}
}

func TestConcurrentRun(t *testing.T) {
	b := starbox.New("test")
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := b.Run(fmt.Sprintf(`a = (%d * (1 << 20)) * %d; print(a)`, i+1, i+2))
			if err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
}

func BenchmarkRunBox(b *testing.B) {
	s := hereDoc(`
		a = 10
		b = 20
		c = 30
		def mul(*args):
			v = 1
			for a in args:
				v *= a
			return v
		d = mul(a, b, c)
	`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		box := starbox.New("test")
		_, err := box.Run(s)
		if err != nil {
			b.Errorf("unexpected error: %v", err)
		}
	}
}

func BenchmarkRunSimpleScript(b *testing.B) {
	box := starbox.New("test")
	b.ReportAllocs()
	b.ResetTimer()
	script := `a = 10; b = 20; c = a + b`
	for i := 0; i < b.N; i++ {
		_, err := box.Run(script)
		if err != nil {
			b.Error(err)
		}
	}
}

func BenchmarkRunScript(b *testing.B) {
	s := hereDoc(`
		a = 10
		b = 20
		c = 30
		def mul(*args):
			v = 1
			for a in args:
				v *= a
			return v
		d = mul(a, b, c)
	`)
	box := starbox.New("test")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := box.Run(s)
		if err != nil {
			b.Errorf("unexpected error: %v", err)
		}
	}
}
