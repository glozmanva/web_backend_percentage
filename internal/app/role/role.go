package role

type Role string

const (
	Buyer   Role = "buyer"
	Manager Role = "manager"
	Admin   Role = "admin"
)

func (r Role) Valid() bool { return r == Buyer || r == Manager || r == Admin }
