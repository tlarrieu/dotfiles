package main

// Notification at the bottom center, where the agents' are: green, red once
// failed, each replacing the last.

type toldNote struct {
	failed bool
	text   string
}

// notifier: one that can't be shown (no notify-send, no one listening) goes
// to missed.
func notifier(send func(id string, failed bool, text string) (string, error), missed func(toldNote)) func(failed bool, text string) {
	notes := make(chan toldNote, 64)
	go func() {
		id := ""
		for n := range notes {
			next, err := send(id, n.failed, n.text)
			if err != nil {
				missed(n)
				continue
			}
			id = next
		}
	}()
	return func(failed bool, text string) { notes <- toldNote{failed, text} }
}
