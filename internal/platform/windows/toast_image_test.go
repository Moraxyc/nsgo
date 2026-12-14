//go:build windows

package windows

import (
	"encoding/xml"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestToastXMLImage(t *testing.T) {
	var parsed struct {
		Images []struct {
			Placement string `xml:"placement,attr"`
			Src       string `xml:"src,attr"`
		} `xml:"visual>binding>image"`
	}
	iconURI := "file:///C:/Users/Ada/avatar%201.png"
	imgURI := "file:///C:/Users/Ada/photo.jpg"
	n := driver.Notification{
		ID:    "msg:1",
		Title: "Ada",
		Body:  "Hello",
		Icon:  driver.ImageSource{URI: iconURI},
		Image: driver.ImageSource{URI: imgURI},
	}
	if err := xml.Unmarshal([]byte(toastXML(n, toastLaunch("msg:1"), false)), &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Images) != 2 || parsed.Images[0].Placement != "appLogoOverride" || parsed.Images[0].Src != iconURI ||
		parsed.Images[1].Placement != "" || parsed.Images[1].Src != imgURI {
		t.Fatalf("images = %+v, want appLogoOverride %q then inline %q", parsed.Images, iconURI, imgURI)
	}

	parsed.Images = nil
	if err := xml.Unmarshal([]byte(toastXML(driver.Notification{ID: "msg:2", Title: "Bo"}, toastLaunch("msg:2"), false)), &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Images) != 0 {
		t.Fatalf("imageless toast emitted images: %+v", parsed.Images)
	}
}
