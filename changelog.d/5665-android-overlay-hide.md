### Fixed

- Keep an Android overlay open when the app hides it while its service starts. (#5665 by @oneo-me)
- Call `OnEnd` again for an Android overlay refused as it opens, which also blocked opening another. (#5665 by @oneo-me)
- Deliver touches and other input to Android overlays again. (#5665 by @oneo-me)
- Draw text in Android overlays again. (#5665 by @oneo-me)
- Keep an Android 10 overlay clear of the display cutout in the frame it reports. (#5665 by @oneo-me)
- Open an Android overlay requested as the activity is recreated, which blocked opening another. (#5665 by @oneo-me)
