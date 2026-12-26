package filter

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// InstallOptions is what block on hands the filter.
type InstallOptions struct {
	Version string
	Exe     string // the privatize running now; copied to BinaryPath
	// Scams is the scam list with CLI Pro; nil leaves the one already there, NoScams removes it.
	Scams       []string
	ScamVersion string
	NoScams     bool
	// Learned are addresses to carry over (from an older hosts-file block).
	Learned []string
}

// Problems Install can report. Each leaves the computer as it was.
var (
	ErrBusy       = errors.New("something else on this computer already answers lookups")
	ErrNoDNS      = errors.New("couldn't find this network's DNS server")
	ErrNoStart    = errors.New("the filter didn't start")
	ErrNotReached = errors.New("lookups don't reach the filter")
)

// Active says whether the filter is turned on (and hasn't given up).
func Active() (State, bool) {
	st, ok := LoadState()
	return st, ok && st.GaveUp == ""
}

// Install turns the filter on, or brings it up to date when it's on: it starts the filter as a system service,
// points the system's lookups at it, and checks that they arrive. If any step fails, everything is put back.
func Install(o InstallOptions) error {
	if err := Supported(); err != nil {
		return err
	}
	st, had := LoadState()
	if had && st.GaveUp != "" {
		// Start over. Giving up put every setting back, so what's saved is out of date: the user may have changed
		// their DNS since.
		had = false
		st.GaveUp, st.Starts, st.Saved = "", nil, nil
	}
	// The DNS servers the user chose, kept before anything changes: the filter forwards to them.
	recordSystem(&st)
	running := had && serviceRunning()
	if !running {
		pc, ln, err := Listen(ListenAddr())
		if err != nil {
			return fmt.Errorf("%w at %s", ErrBusy, ListenAddr())
		}
		pc.Close()
		ln.Close()
	}
	ups := discoverUpstreams(st)
	if len(ups) == 0 {
		return ErrNoDNS
	}
	if !probe(ups) {
		return fmt.Errorf("%w: %s didn't answer", ErrNoDNS, strings.Join(ups, ", "))
	}
	if !had {
		st.On = time.Now().Unix()
	}
	st.Version, st.Addr, st.Upstreams, st.Starts = o.Version, ListenAddr(), ups, nil
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return err
	}
	switch {
	case o.NoScams:
		os.Remove(filepath.Join(Dir(), ScamsFile))
		st.Scams = ""
	case o.Scams != nil:
		if err := writeAtomic(filepath.Join(Dir(), ScamsFile), []byte(strings.Join(o.Scams, "\n")+"\n"), 0o644); err != nil {
			return err
		}
		st.Scams = o.ScamVersion
	}
	if len(o.Learned) > 0 {
		f, err := os.OpenFile(filepath.Join(Dir(), LearnedFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			fmt.Fprintln(f, strings.Join(o.Learned, "\n"))
			f.Close()
		}
	}
	if b, err := os.ReadFile(filepath.Join(CounterDir(), TodayFile)); err == nil && !had { // go on from the counter's numbers
		WriteToday(Dir(), b)
	}
	if err := copyBinary(o.Exe, BinaryPath()); err != nil {
		return err
	}
	if err := SaveState(st); err != nil {
		return err
	}
	var err error
	if running {
		err = restartService()
	} else {
		err = installService()
	}
	if err == nil && !waitReady(o.Version, 8*time.Second) {
		err = ErrNoStart
	}
	if err != nil {
		// Lookups mustn't stay pointed at a filter that isn't there: put them back before removing it.
		if had {
			restoreSystem(st)
		}
		removeService()
		cleanDir()
		FlushCache()
		return fmt.Errorf("%w: %v", ErrNoStart, err)
	}
	if err := pointSystem(&st); err != nil {
		restoreSystem(st)
		removeService()
		cleanDir()
		return err
	}
	if err := SaveState(st); err != nil {
		return err
	}
	FlushCache()
	if ok, where := Check(6 * time.Second); !ok {
		if had && running {
			// It was on and running before, and is again: lookups going elsewhere (a VPN, say) is how it was, so
			// it stays, and comes into use when they come back. block status says where they go.
			return nil
		}
		Uninstall()
		if where != "" {
			return fmt.Errorf("%w: they go to %s instead (a VPN, or another app that filters lookups?)", ErrNotReached, where)
		}
		return ErrNotReached
	}
	return nil
}

// Uninstall turns the filter off: the system's lookups go back to how they were, and everything the filter added is
// removed. It's safe to run when the filter is off.
func Uninstall() error {
	st, had := LoadState()
	var first error
	if had {
		if err := restoreSystem(st); err != nil {
			first = err
		}
	}
	if err := removeService(); err != nil && first == nil {
		first = err
	}
	if first != nil && had {
		// Settings that couldn't be put back are still saved, so running off again can put them back.
		st.GaveUp = "it was turned off, but some settings couldn't be put back"
		SaveState(st)
		FlushCache()
		return first
	}
	if err := removeCA(); err != nil { // the block page's certificate: the system stops trusting it first
		st.GaveUp = "it was turned off, but the block page's certificate couldn't be removed"
		SaveState(st)
		return err
	}
	removePageAddress()
	cleanDir()
	FlushCache()
	return first
}

// Repoint sends the system's lookups to the running filter again (block update does, in case something changed
// them).
func Repoint() error {
	st, ok := Active()
	if !ok {
		return errors.New("the filter isn't on")
	}
	if err := pointSystem(&st); err != nil {
		return err
	}
	if err := SaveState(st); err != nil {
		return err
	}
	FlushCache()
	return nil
}

// Installed says whether there's anything of the filter on this computer (on, or given up).
func Installed() bool {
	_, ok := LoadState()
	return ok
}

func cleanDir() {
	if CounterInstalled() { // today's counts go on in the counter
		os.Rename(filepath.Join(Dir(), TodayFile), filepath.Join(CounterDir(), TodayFile))
	}
	// Not the block page's certificate: only removeCA deletes it, after the system stops trusting it.
	for _, n := range []string{stateFile, statusFile, ScamsFile, LearnedFile, TodayFile, TodayFile + ".tmp", "filter.log", "crash-test", filepath.Base(BinaryPath()), stateFile + ".tmp", statusFile + ".tmp"} {
		os.Remove(filepath.Join(Dir(), n))
	}
	os.Remove(BinaryPath())
	os.Remove(SocketPath())
	os.Remove(Dir()) // only if empty
	os.Remove(filepath.Dir(BinaryPath()))
}

func copyBinary(from, to string) error {
	if p, err := filepath.EvalSymlinks(from); err == nil {
		from = p
	}
	if from == to {
		return nil
	}
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	return writeAtomic(to, b, 0o755)
}

// query builds a DNS question.
func query(name string, qtype uint16) []byte {
	var id [2]byte
	rand.Read(id[:])
	msg := []byte{id[0], id[1], 0x01, 0x00, 0, 1, 0, 0, 0, 0, 0, 0}
	for _, l := range strings.Split(name, ".") {
		msg = append(msg, byte(len(l)))
		msg = append(msg, l...)
	}
	msg = append(msg, 0)
	msg = binary.BigEndian.AppendUint16(msg, qtype)
	return binary.BigEndian.AppendUint16(msg, 1)
}

// probe says whether one of the DNS servers answers.
func probe(ups []string) bool {
	for _, up := range ups {
		if resp, err := exchangeUDP(up, query("apple.com", typeA), 3*time.Second); err == nil && len(resp) > 12 {
			return true
		}
	}
	return false
}

// Ping asks the filter for its version; "" when it doesn't answer.
func Ping(timeout time.Duration) string {
	resp, err := exchangeUDP(ListenAddr(), query(StatusName, typeTXT), timeout)
	if err != nil || len(resp) < 12 || binary.BigEndian.Uint16(resp[6:]) == 0 {
		return ""
	}
	// The TXT text is the last bytes: a length, then the text.
	q, ok := questionEnd(resp)
	if !ok || q+12 > len(resp) {
		return ""
	}
	rd := resp[q+12:]
	if len(rd) < 1 || int(rd[0])+1 > len(rd) {
		return ""
	}
	return strings.TrimPrefix(string(rd[1:1+int(rd[0])]), "privatize-filter ")
}

func waitReady(version string, timeout time.Duration) bool {
	end := time.Now().Add(timeout)
	for time.Now().Before(end) {
		if v := Ping(500 * time.Millisecond); v == version {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

// Check looks a made-up name up the way any app would, and says whether the filter saw it. When it didn't, where
// is the DNS server lookups go to instead, if the system says.
func Check(timeout time.Duration) (ok bool, where string) {
	conn, err := net.DialTimeout("unix", SocketPath(), 2*time.Second)
	if err != nil {
		_, where = systemPointed()
		return false, where
	}
	defer conn.Close()
	var b [6]byte
	rand.Read(b[:])
	name := "c" + hex.EncodeToString(b[:]) + CheckSuffix
	seen := make(chan struct{})
	go func() {
		sc := bufio.NewScanner(conn)
		for sc.Scan() {
			var e Event
			if json.Unmarshal(sc.Bytes(), &e) == nil && e.Name == name {
				close(seen)
				return
			}
		}
	}()
	end := time.Now().Add(timeout)
	for time.Now().Before(end) {
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		net.DefaultResolver.LookupHost(ctx, name)
		cancel()
		select {
		case <-seen:
			return true, ""
		case <-time.After(300 * time.Millisecond):
		}
	}
	_, where = systemPointed()
	return false, where
}

// Pointed says whether the system's lookups are set to go to the filter, and if not, where they go.
func Pointed() (bool, string) { return systemPointed() }

// AppDNS is the address the Privatize app's VPN answers lookups on, on a Mac.
const AppDNS = "10.111.222.2"

// AppBlocking says whether the Privatize app's VPN handles this computer's lookups, so the app blocks already.
func AppBlocking() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	_, where := systemPointed()
	return where == AppDNS
}

// Running says whether the filter answers now.
func Running() bool { return Ping(time.Second) != "" }

// Conn is a connection to the running filter: its events, and a way to add addresses.
type Conn struct {
	w      io.Writer
	close  func() error
	Events chan Event
}

// Dial connects to the running filter (no password needed for people who can use sudo).
func Dial() (*Conn, error) {
	return dial(SocketPath())
}

func dial(path string) (*Conn, error) {
	c, err := net.DialTimeout("unix", path, 2*time.Second)
	if err != nil {
		return nil, err
	}
	return NewConn(c, c, c.Close), nil
}

// NewConn is a connection over any reader and writer: through `sudo privatize filter watch`, for people who
// can't read the filter's socket themselves.
func NewConn(r io.Reader, w io.Writer, closeFn func() error) *Conn {
	fc := &Conn{w: w, close: closeFn, Events: make(chan Event, 1024)}
	go func() {
		defer close(fc.Events)
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), 1<<20)
		for sc.Scan() {
			var e Event
			if json.Unmarshal(sc.Bytes(), &e) == nil {
				fc.Events <- e
			}
		}
	}()
	return fc
}

// Add asks the filter to block names; it answers with an "added" event for each one it added.
func (fc *Conn) Add(names []string) error {
	_, err := io.WriteString(fc.w, "add "+strings.Join(names, " ")+"\n")
	return err
}

// Allow unblocks name until a time (0: for good); the filter answers with an "allowed" event.
func (fc *Conn) Allow(name string, until time.Time) error {
	u := int64(0)
	if !until.IsZero() {
		u = until.Unix()
	}
	_, err := fmt.Fprintf(fc.w, "allow %d %s\n", u, name)
	return err
}

// Unallow blocks name again; the filter answers with an "unallowed" event.
func (fc *Conn) Unallow(name string) error {
	_, err := fmt.Fprintf(fc.w, "unallow %s\n", name)
	return err
}

// Recent asks for the names blocked lately and waits for the answer (skipping the lookups that stream past).
func (fc *Conn) Recent(timeout time.Duration) ([]Recent, error) {
	if _, err := io.WriteString(fc.w, "recent\n"); err != nil {
		return nil, err
	}
	return fc.wait("recent", "", timeout)
}

// AskToday asks for today's counts; they come as a "today" event.
func (fc *Conn) AskToday() error {
	_, err := io.WriteString(fc.w, "today\n")
	return err
}

// Today asks for today's counts and waits for them. What streamed past before them is in them.
func (fc *Conn) Today(timeout time.Duration) (json.RawMessage, error) {
	if err := fc.AskToday(); err != nil {
		return nil, err
	}
	end := time.After(timeout)
	for {
		select {
		case e, ok := <-fc.Events:
			if !ok {
				return nil, errors.New("the filter closed the connection")
			}
			if e.Kind == "today" {
				return e.Today, nil
			}
		case <-end: // one from an older version, say
			return nil, errors.New("the filter didn't answer")
		}
	}
}

// Wait waits for an event of a kind about name ("" any), and returns the "recent" list if it carries one.
func (fc *Conn) wait(kind, name string, timeout time.Duration) ([]Recent, error) {
	end := time.After(timeout)
	for {
		select {
		case e, ok := <-fc.Events:
			if !ok {
				return nil, errors.New("the filter closed the connection")
			}
			if e.Kind == kind && (name == "" || e.Name == name) {
				return e.Recent, nil
			}
		case <-end:
			return nil, errors.New("the filter didn't answer")
		}
	}
}

// WaitFor waits for the filter to confirm an allow or unallow of name.
func (fc *Conn) WaitFor(kind, name string, timeout time.Duration) error {
	_, err := fc.wait(kind, name, timeout)
	return err
}

// Close ends the connection.
func (fc *Conn) Close() error { return fc.close() }

// Relay is `privatize filter watch`: the filter's socket on standard input and output, for live run through sudo.
func Relay(path string, in io.Reader, out io.Writer) error {
	c, err := net.DialTimeout("unix", path, 2*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	go io.Copy(c, in)
	_, err = io.Copy(out, c)
	return err
}
