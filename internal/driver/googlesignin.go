package driver

// GoogleSignInRequest is an ItemSignInWithGoogle's request, as core.GoogleSignInOptions:
// ServerClientID is the OAuth 2.0 Web client ID for the app's backend server, and Nonce
// is the lowercase hex SHA-256 of the caller's raw nonce, "" for none.
type GoogleSignInRequest struct {
	ServerClientID             string
	Nonce                      string
	FilterByAuthorizedAccounts bool
	AutoSelectEnabled          bool
	HostedDomainFilter         string
}

// GoogleCredential is what EventSignInWithGoogle answers a sign-in with, as core.GoogleCredential.
type GoogleCredential struct {
	ID                string
	IDToken           string
	DisplayName       string
	GivenName         string
	FamilyName        string
	ProfilePictureURI string
	PhoneNumber       string
}

// Why a GoogleSignInAnswer has no credential to give, as core.GoogleSignInError.
const (
	GoogleSignInCancelled     = "cancelled"
	GoogleSignInNoCredentials = "noCredentials"
	GoogleSignInFailed        = "failed"
	GoogleSignInUnavailable   = "unavailable"
)

// GoogleSignInAnswer is what EventSignInWithGoogle answers an ItemSignInWithGoogle with.
type GoogleSignInAnswer struct {
	Credential *GoogleCredential
	Error      string
	Message    string
}
