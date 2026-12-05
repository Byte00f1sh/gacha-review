package bench

// UserError is a message safe to show in the UI.
type UserError struct {
	Status int
	Msg    string
}

func (e *UserError) Error() string { return e.Msg }

func ue(status int, msg string) error {
	return &UserError{Status: status, Msg: msg}
}
