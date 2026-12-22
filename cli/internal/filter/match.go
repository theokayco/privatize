package filter

import "strings"

// Why a name was blocked.
const (
	WhyList     = "list"     // a data-collector list
	WhyScam     = "scam"     // the scam list (CLI Pro)
	WhyLearned  = "learned"  // added on this computer (live, or block add)
	WhyDisguise = "disguise" // the name points to a blocked one: a data collector under a site's own address
	WhyAllowed  = "allowed"  // not blocked: someone unblocked it (in events only)
)

// Rules are what the filter blocks. Domains cover every address under them, exact names only themselves, and
// protected names (sign-in pages and the like) are never blocked, even under a blocked domain.
type Rules struct {
	domains   map[string]string // domain → why
	exact     map[string]string // name → why
	protected map[string]bool
	learned   map[string]bool // exact names added on this computer
}

// NewRules starts empty rules.
func NewRules() *Rules {
	return &Rules{domains: map[string]string{}, exact: map[string]string{}, protected: map[string]bool{}, learned: map[string]bool{}}
}

// AddLearned blocks a name added on this computer.
func (r *Rules) AddLearned(name string) {
	if n := clean(name); n != "" {
		r.learned[n] = true
	}
}

// WithLearned is the rules plus more learned names. The big lists are shared, not copied, so it's quick; the
// rules it's made from aren't changed (lookups may be reading them).
func (r *Rules) WithLearned(names []string) *Rules {
	nr := *r
	nr.learned = make(map[string]bool, len(r.learned)+len(names))
	for n := range r.learned {
		nr.learned[n] = true
	}
	for _, n := range names {
		if c := clean(n); c != "" {
			nr.learned[c] = true
		}
	}
	return &nr
}

// clean lowers a name and drops a final dot; "" when it isn't a name the filter can use.
func clean(name string) string {
	name = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
	if name == "" || !strings.Contains(name, ".") || strings.ContainsAny(name, " /:@*") {
		return ""
	}
	return name
}

// AddDomain blocks name and everything under it.
func (r *Rules) AddDomain(name, why string) {
	if n := clean(name); n != "" {
		if _, ok := r.domains[n]; !ok {
			r.domains[n] = why
		}
	}
}

// AddExact blocks name only.
func (r *Rules) AddExact(name, why string) {
	if n := clean(name); n != "" {
		if _, ok := r.exact[n]; !ok {
			r.exact[n] = why
		}
	}
}

// Protect keeps name from ever being blocked.
func (r *Rules) Protect(name string) {
	if n := clean(name); n != "" {
		r.protected[n] = true
	}
}

// Size is how many entries the rules hold.
func (r *Rules) Size() int { return len(r.domains) + len(r.exact) + len(r.learned) }

// Count is how many entries were added for why.
func (r *Rules) Count(why string) int {
	n := 0
	if why == WhyLearned {
		n += len(r.learned)
	}
	for _, w := range r.domains {
		if w == why {
			n++
		}
	}
	for _, w := range r.exact {
		if w == why {
			n++
		}
	}
	return n
}

// Blocked says whether name is blocked, and why.
// signIn are addresses for signing in and accounts, never blocked, with every address under them: blocking them
// would lock people out of their computer's account, mail or the Privatize CLI itself.
var signIn = []string{
	"appleid.apple.com", "idmsa.apple.com", "gsa.apple.com", "iforgot.apple.com", "account.apple.com",
	"login.live.com", "login.microsoftonline.com", "login.microsoft.com", "login.windows.net", "account.microsoft.com",
	"accounts.google.com", "oauth2.googleapis.com", "accounts.youtube.com",
	"privatize.app", "privatize.net",
}

// SignIn says whether name is a sign-in address, or one under it.
func SignIn(name string) bool {
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	for _, s := range signIn {
		if name == s || strings.HasSuffix(name, "."+s) {
			return true
		}
	}
	return false
}

func (r *Rules) Blocked(name string) (bool, string) {
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	if name == "" || r.protected[name] || SignIn(name) {
		return false, ""
	}
	if why, ok := r.exact[name]; ok {
		return true, why
	}
	if r.learned[name] {
		return true, WhyLearned
	}
	for s := name; ; {
		if why, ok := r.domains[s]; ok {
			return true, why
		}
		i := strings.IndexByte(s, '.')
		if i < 0 {
			return false, ""
		}
		s = s[i+1:]
		if !strings.Contains(s, ".") { // never a whole top-level domain
			return false, ""
		}
	}
}

// Has says whether name is blocked by an entry of its own (not only by a domain above it).
func (r *Rules) Has(name string) bool {
	n := clean(name)
	_, e := r.exact[n]
	_, d := r.domains[n]
	return e || d || r.learned[n]
}
