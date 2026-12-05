package model

// GoogleIdentity is what Google vouches for after a sign-in. Subject is the stable account id; the email can change.
type GoogleIdentity struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
}

// LoginState is the server side of one started Google sign-in. The nonce also sits in the browser's cookie, so a
// callback that was not started by the same browser is refused.
type LoginState struct {
	Verifier string `json:"verifier"`
	Nonce    string `json:"nonce"`
}
