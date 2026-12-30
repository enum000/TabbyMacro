package main

// trayTip — подпись, которая всплывает над значком в трее.
func trayTip(s State) string {
	switch {
	case s.Mode == "idle":
		return title
	case s.Paused:
		return title + ": пауза"
	case s.Mode == "run" && s.Field != "":
		return title + ": работает, " + s.Field
	}
	return title + ": работает"
}
