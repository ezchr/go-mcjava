package limits

import (
	"github.com/ezchr/go-mcjava/v776"
	"github.com/ezchr/go-mcjava/v777"
	"github.com/ezchr/go-mcjava/v778"
)

// Tables are the supported versions' limit tables, oldest first. A new version's goes at the end
// (see the README's "Adding a version").
var Tables = []*Table{
	{Version: v776.LimitsVersion, Protocol: v776.LimitsProtocol, Sigs: v776.LimitSigs, Consts: v776.LimitConstants},
	{Version: v777.LimitsVersion, Protocol: v777.LimitsProtocol, Sigs: v777.LimitSigs, Consts: v777.LimitConstants},
	{Version: v778.LimitsVersion, Protocol: v778.LimitsProtocol, Sigs: v778.LimitSigs, Consts: v778.LimitConstants},
}

var sets, setErrs = func() ([]*Set, []error) {
	var out []*Set
	var errs []error
	for _, t := range Tables {
		s, e := NewSet(t)
		out = append(out, s)
		errs = append(errs, e...)
	}
	return out, errs
}()

// For returns the limits of the version of protocol: the newest supported version not newer than
// it (the oldest for an older protocol). A reader takes them from the client's protocol, so that
// it accepts what that version's vanilla server accepts and refuses the rest.
func For(protocol int32) *Set {
	s := sets[0]
	for _, x := range sets[1:] {
		if x.Protocol <= protocol {
			s = x
		}
	}
	return s
}

// Newest returns the limits of the newest supported version: what values stored in the newest
// wire form (item stacks) are held to.
func Newest() *Set { return sets[len(sets)-1] }

// Errors lists the Set fields a table has no value for (the tests fail on any: a reader would
// refuse everything).
func Errors() []error { return setErrs }
