### Fixed

- Stop drawing and report `GPUErrorOutOfMemory` and `GPULostOutOfMemory` on Android when OpenGL ES runs out of memory. (#5506 by @oneo-me)
- Leave Android shader views transparent with `OnError` and skip compressed canvas blits on OpenGL ES out-of-memory. (#5506 by @oneo-me)
