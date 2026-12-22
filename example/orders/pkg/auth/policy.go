package auth

// Policy is the access rule of one entry point. The zero Policy admits nobody,
// so an entry point registered without a rule stays closed.
type Policy struct {
	Public bool   // no credential needed: health checks only
	Action string // permission the verified caller must hold
}

func (p Policy) String() string {
	if p.Public {
		return "public"
	}
	return p.Action
}
