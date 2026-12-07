package input

// Injector injects parsed input events into the host OS.
type Injector interface {
	Inject(ev Event) error
}
