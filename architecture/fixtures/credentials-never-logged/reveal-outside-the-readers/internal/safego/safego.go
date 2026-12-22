package safego

func Go(f func()) {
	go f()
}
