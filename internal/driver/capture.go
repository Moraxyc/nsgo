package driver

// NoCapture is how a platform without runtime surface capture reports it.
const NoCapture = "this platform has no surface capture"

// CaptureResult answers a capture request with the PNG or an error.
func CaptureResult(count uint32, png []byte, err error) Event {
	if err != nil {
		return Event{Kind: EventFiles, Count: count, Text: err.Error()}
	}
	return Event{Kind: EventFiles, Count: count, Data: png, Finished: true}
}

// ImagesResult answers a pick of images with files as r asks for them, and with how many the user chose, which a limit may have cut.
func ImagesResult(count uint32, r PickRequest, files []PickedFile, chosen int) Event {
	return Event{Kind: EventPick, Count: count, Data: FinishPick(r, files, nil), Index: chosen}
}

// PickResult answers a pick of files, media or folders with what a test picked, none when it cancelled, or an error.
func PickResult[T File | Directory](count uint32, picked []T, err error) Event {
	if err != nil {
		return Event{Kind: EventFiles, Count: count, Text: err.Error()}
	}
	return Event{Kind: EventFiles, Count: count, Data: picked}
}
