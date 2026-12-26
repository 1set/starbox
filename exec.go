package starbox

import (
	"errors"
	"fmt"
	"math/big"
	"path"
	"reflect"
	"sort"
	"time"

	"github.com/1set/starlet"
	"github.com/psanford/memfs"
	"go.starlark.net/starlark"
)

// Run executes a script and returns the converted output.
func (s *Starbox) Run(script string) (starlet.StringAnyMap, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// prepare environment
	if err := s.prepareScriptEnv(script); err != nil {
		return nil, err
	}

	// run
	s.markRun()
	return s.applyOutputLimit(s.mac.Run())
}

// RunFile executes a script file and returns the converted output.
func (s *Starbox) RunFile(file string) (starlet.StringAnyMap, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// prepare environment
	if err := s.prepareEnv(); err != nil {
		return nil, err
	}

	// run
	s.markRun()
	return s.applyOutputLimit(s.mac.RunFile(file, s.scriptFS, nil))
}

// RunTimeout executes a script and returns the converted output.
func (s *Starbox) RunTimeout(script string, timeout time.Duration) (starlet.StringAnyMap, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// prepare environment
	if err := s.prepareScriptEnv(script); err != nil {
		return nil, err
	}

	// run
	s.markRun()
	return s.applyOutputLimit(s.mac.RunWithTimeout(timeout, nil))
}

// REPL starts a REPL session.
func (s *Starbox) REPL() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// prepare environment -- no need to set script content
	if err := s.prepareScriptEnv(""); err != nil {
		return err
	}

	// run
	s.markRun()
	s.mac.REPL()
	return nil
}

// RunInspect executes a script and then REPL with result and returns the converted output.
func (s *Starbox) RunInspect(script string) (starlet.StringAnyMap, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// prepare environment
	if err := s.prepareScriptEnv(script); err != nil {
		return nil, err
	}

	// run script
	s.markRun()
	out, err := s.mac.Run()

	// repl
	s.mac.REPL()
	return s.applyOutputLimit(out, err)
}

// InspectCondFunc is a function type for inspecting the converted output of Run*() and decide whether to continue.
type InspectCondFunc func(starlet.StringAnyMap, error) bool

// RunInspectIf executes a script and then REPL with result and returns the converted output, if the condition is met.
// The condition function is called with the converted output and the error from Run*(), and returns true if REPL is needed.
func (s *Starbox) RunInspectIf(script string, cond InspectCondFunc) (starlet.StringAnyMap, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// prepare environment
	if err := s.prepareScriptEnv(script); err != nil {
		return nil, err
	}

	// run script
	s.markRun()
	out, err := s.mac.Run()

	// repl
	if cond(out, err) {
		s.mac.REPL()
	}
	return s.applyOutputLimit(out, err)
}

// CallStarlarkFunc executes a function defined in Starlark with arguments and returns the converted output.
func (s *Starbox) CallStarlarkFunc(name string, args ...interface{}) (interface{}, error) {
	if s == nil || s.mac == nil {
		return nil, errors.New("no starlet machine")
	}

	// lock it
	s.mu.Lock()
	defer s.mu.Unlock()

	// call it
	return s.mac.Call(name, args...)
}

// OutputLimitExceededError marks a run whose result exceeded the configured
// output-entry limit (SetMaxOutputEntries). It is reachable via errors.As and
// is one of the typed run errors STAR-8's RunError taxonomy will classify.
type OutputLimitExceededError struct {
	Limit uint // the configured maximum number of result entries
	Count uint // the number of result entries the run actually produced
}

// Error returns the error message.
func (e OutputLimitExceededError) Error() string {
	return fmt.Sprintf("output exceeded the entry limit (%d > %d)", e.Count, e.Limit)
}

// OutputBytesLimitExceededError marks a run whose returned result exceeded the
// configured output byte limit (SetMaxOutputBytes). It is reachable via
// errors.As and classified under RunErrorOutputLimit by ClassifyRunError.
type OutputBytesLimitExceededError struct {
	Limit uint64 // the configured maximum result payload size in bytes
	Bytes uint64 // the measured byte count when the limit was exceeded
}

// Error returns the error message.
func (e OutputBytesLimitExceededError) Error() string {
	return fmt.Sprintf("output exceeded the byte limit (%d > %d)", e.Bytes, e.Limit)
}

// applyOutputLimit enforces the configured max output-entry and max output-byte
// limits on a successful run's result: a result exceeding either limit is
// withheld and a typed OutputLimitExceededError or
// OutputBytesLimitExceededError is returned instead. A zero limit (the default)
// means unlimited. Both are post-hoc policy gates on the returned result, not
// in-flight memory guards - use SetMaxExecutionSteps (or worker isolation) to
// bound execution resources.
func (s *Starbox) applyOutputLimit(out starlet.StringAnyMap, err error) (starlet.StringAnyMap, error) {
	if err != nil {
		return out, err
	}
	if s.maxOutputEntries > 0 {
		if n := uint(len(out)); n > s.maxOutputEntries {
			return nil, OutputLimitExceededError{Limit: s.maxOutputEntries, Count: n}
		}
	}
	if s.maxOutputBytes > 0 {
		if n := measureOutputBytes(out, s.maxOutputBytes); n > s.maxOutputBytes {
			return nil, OutputBytesLimitExceededError{Limit: s.maxOutputBytes, Bytes: n}
		}
	}
	return out, nil
}

type outputByteCounter struct {
	limit uint64
	total uint64
	seen  map[uintptr]struct{}
}

func (c *outputByteCounter) add(n uint64) bool {
	if n > ^uint64(0)-c.total {
		c.total = ^uint64(0)
	} else {
		c.total += n
	}
	return c.total > c.limit
}

func (c *outputByteCounter) enterPtr(ptr uintptr) bool {
	if _, ok := c.seen[ptr]; ok {
		return false
	}
	c.seen[ptr] = struct{}{}
	return true
}

func measureOutputBytes(out starlet.StringAnyMap, limit uint64) uint64 {
	c := outputByteCounter{
		limit: limit,
		seen:  make(map[uintptr]struct{}),
	}
	keys := make([]string, 0, len(out))
	for k := range out {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if c.add(uint64(len(k))) || c.measure(out[k]) {
			return c.total
		}
	}
	return c.total
}

func (c *outputByteCounter) measure(v interface{}) bool {
	switch x := v.(type) {
	case nil:
		return c.add(4)
	case string:
		return c.add(uint64(len(x)))
	case []byte:
		return c.add(uint64(len(x)))
	case bool:
		return c.add(1)
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return c.add(8)
	case *big.Int:
		if x == nil {
			return c.add(4)
		}
		return c.add(uint64(len(x.String())))
	case starlark.String:
		return c.add(uint64(len(string(x))))
	case starlark.Bytes:
		return c.add(uint64(len(string(x))))
	case starlark.Value:
		return c.add(uint64(len(x.String())))
	}

	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Slice, reflect.Array:
		if c.add(2) {
			return true
		}
		if rv.Kind() == reflect.Slice && rv.Len() > 0 {
			ptr := rv.Pointer()
			if !c.enterPtr(ptr) {
				return false
			}
			defer delete(c.seen, ptr)
		}
		for i := 0; i < rv.Len(); i++ {
			if c.measure(rv.Index(i).Interface()) {
				return true
			}
		}
		return false
	case reflect.Map:
		if c.add(2) {
			return true
		}
		if !rv.IsNil() {
			ptr := rv.Pointer()
			if !c.enterPtr(ptr) {
				return false
			}
			defer delete(c.seen, ptr)
		}
		iter := rv.MapRange()
		for iter.Next() {
			if c.measure(iter.Key().Interface()) || c.measure(iter.Value().Interface()) {
				return true
			}
		}
		return false
	case reflect.Ptr:
		if rv.IsNil() {
			return c.add(4)
		}
		ptr := rv.Pointer()
		if !c.enterPtr(ptr) {
			return false
		}
		defer delete(c.seen, ptr)
		return c.measure(rv.Elem().Interface())
	default:
		return c.add(uint64(len(fmt.Sprint(v))))
	}
}

// markRun records the start of a run: it bumps the run counter and clears the
// per-run result slot, so output() is once-PER-RUN (reset at each run start)
// rather than once per Box lifetime. The caller holds s.mu.
func (s *Starbox) markRun() {
	s.hasExec = true
	s.execTimes++
	s.result = nil
	s.resultSet = false
}

func (s *Starbox) prepareScriptEnv(script string) (err error) {
	// if it's not the first run, set the script content only
	if s.hasExec {
		s.mac.SetScriptContent([]byte(script))
		return nil
	}

	// prepare environment
	if err = s.prepareEnv(); err != nil {
		return err
	}

	// set script
	s.mac.SetScript("box.star", []byte(script), s.scriptFS)

	// all is done
	return nil
}

func (s *Starbox) prepareEnv() (err error) {
	// set custom tag and print function
	if s.structTag != "" {
		s.mac.SetCustomTag(s.structTag)
	}
	if s.printFunc != nil {
		s.mac.SetPrintFunc(s.printFunc)
	}

	// set variables
	s.mac.SetGlobals(s.globals)

	// extract module loaders
	preMods, lazyMods, modNames, err := s.extractModLoaders()
	if err != nil {
		return err
	}

	// set modules to machine
	if len(preMods) > 0 || len(lazyMods) > 0 {
		s.mac.SetPreloadModules(preMods)
		s.mac.SetLazyloadModules(lazyMods)
	}

	// prepare script modules
	s.scriptFS = s.modFS
	if len(s.scriptMods) > 0 && s.modFS == nil {
		rootFS := memfs.New()
		// materialize in sorted name order so parent-directory creation and the
		// resulting __modules__ ordering are deterministic, not map-iteration random.
		fps := make([]string, 0, len(s.scriptMods))
		for fp := range s.scriptMods {
			fps = append(fps, fp)
		}
		sort.Strings(fps)
		for _, fp := range fps {
			// policy load gate (A4): a script module the policy does not permit
			// is not materialized, so the script cannot load() it. Gated by the
			// registered (.star) name, consistent with DescribeSurface.
			if !s.policyAllows(fp) {
				continue
			}
			// create parent directories first so a nested-path module script
			// (e.g. "lib/util.star") writes into an existing tree - memfs
			// WriteFile does not create intermediate directories on its own.
			if dir := path.Dir(fp); dir != "." && dir != "/" {
				if err := rootFS.MkdirAll(dir, 0755); err != nil {
					return err
				}
			}
			if err := rootFS.WriteFile(fp, []byte(s.scriptMods[fp]), 0644); err != nil {
				return err
			}
			modNames = append(modNames, fp)
		}
		s.scriptFS = rootFS
	}

	// set load module names
	s.modNames = modNames
	s.mac.AddGlobals(starlet.StringAnyMap{
		"__modules__": starlarkStringList(modNames),
	})
	return nil
}
