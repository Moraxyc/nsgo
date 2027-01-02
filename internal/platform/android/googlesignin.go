package android

import (
	"encoding/json"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

type googleSignInWireRequest struct {
	Surface                    uint32 `json:"surface"`
	Count                      uint32 `json:"count"`
	ServerClientID             string `json:"serverClientId"`
	Nonce                      string `json:"nonce,omitempty"`
	FilterByAuthorizedAccounts bool   `json:"filterByAuthorizedAccounts,omitempty"`
	AutoSelectEnabled          bool   `json:"autoSelectEnabled,omitempty"`
	HostedDomainFilter         string `json:"hostedDomainFilter,omitempty"`
}

type googleSignInWireReply struct {
	Surface           uint32 `json:"surface"`
	Count             uint32 `json:"count"`
	ID                string `json:"id,omitempty"`
	IDToken           string `json:"idToken,omitempty"`
	DisplayName       string `json:"displayName,omitempty"`
	GivenName         string `json:"givenName,omitempty"`
	FamilyName        string `json:"familyName,omitempty"`
	ProfilePictureURI string `json:"profilePictureUri,omitempty"`
	PhoneNumber       string `json:"phoneNumber,omitempty"`
	Error             string `json:"error,omitempty"`
	Message           string `json:"message,omitempty"`
}

func encodeGoogleSignInRequest(surfaceID, count uint32, r *driver.GoogleSignInRequest) ([]byte, error) {
	return json.Marshal(googleSignInWireRequest{
		Surface:                    surfaceID,
		Count:                      count,
		ServerClientID:             r.ServerClientID,
		Nonce:                      r.Nonce,
		FilterByAuthorizedAccounts: r.FilterByAuthorizedAccounts,
		AutoSelectEnabled:          r.AutoSelectEnabled,
		HostedDomainFilter:         r.HostedDomainFilter,
	})
}

func decodeGoogleSignInReply(payload []byte) (uint32, driver.Event, bool) {
	var r googleSignInWireReply
	if err := json.Unmarshal(payload, &r); err != nil {
		return 0, driver.Event{}, false
	}
	ans := &driver.GoogleSignInAnswer{
		Error:   r.Error,
		Message: r.Message,
	}
	if r.Error == "" && (r.IDToken != "" || r.ID != "") {
		ans.Credential = &driver.GoogleCredential{
			ID:                r.ID,
			IDToken:           r.IDToken,
			DisplayName:       r.DisplayName,
			GivenName:         r.GivenName,
			FamilyName:        r.FamilyName,
			ProfilePictureURI: r.ProfilePictureURI,
			PhoneNumber:       r.PhoneNumber,
		}
	}
	return r.Surface, driver.Event{Kind: driver.EventSignInWithGoogle, Count: r.Count, Data: ans}, true
}
