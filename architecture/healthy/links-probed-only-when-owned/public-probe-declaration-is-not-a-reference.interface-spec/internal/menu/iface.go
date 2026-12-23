package menu

// Prober is what a menu asks of the public address probe; InspectPublic is named here only.
type Prober interface {
	InspectPublic(ctx context.Context, a string) Public
}
