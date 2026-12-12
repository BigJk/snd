//go:build android

package secrets

// Default returns no store on Android. The app provides one through a Bridge.
func Default() Store {
	return Unavailable{Reason: "the app provides no credential store"}
}
