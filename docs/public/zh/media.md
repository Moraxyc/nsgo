---
title: 音频与语音
description: 播放声音和音频流、输出 PCM、录音、显示正在播放的内容、识别语音和朗读文本。
group: 平台功能
order: 67
---

视频和摄像头见[网页视图、视频与摄像头](web-views.md)。

## 音频

`audio.LoadSound` 把短音效加载到内存中，可以同时播放多次：

```go
audio.LoadSound(cx, audio.Source{URI: "asset:sounds/click.wav"}, func(click *audio.Sound, err error) {
	if err != nil {
		return
	}
	click.Play(audio.Voice{})                                  // center, full volume, normal rate
	click.Play(audio.Voice{Volume: 0.5, Rate: 1.2, Pan: -0.5}) // overlaps, panned left
})
```

- `audio.Voice` 设置每次播放的 `Volume`、`Rate` 和 `Pan`，`Offset` 让它从音效中途开始，比如跳过提示音开头的静音。`Volume` 大于 1 时（最大 4）音效比文件本身更响，Android 最大按 1 播放。`FadeIn` 让这次播放从静音渐入，开头落在响亮采样上的声音（比如在接缝处剪开的循环）就不会爆音；通常取 5 到 20 毫秒，Android 会直接以设定的音量开始。`Play` 返回 `audio.Playback` 句柄，用来调整设置、`Pause`、`Resume` 或 `Stop` 这次播放，并观察 `Paused` 与 `Ended`。
- `audio.SetMonoOutput(cx, true)` 将音效、播放器和 `audio.Output` 混缩为单声道，把左右声道等量合入双声道并忽略声像偏移。Android 上开启单声道时，播放器自行解码音源，因此流媒体不报告缓冲，解码器打不开的音源仍以立体声播放。
- `audio.NewPlayer` 流式播放长音频，支持 `Play`、`Pause`、`Seek`、`SetVolume`、`SetRate` 和 `SetMuted`。
- Apple 平台、Windows、Android 和 Web 能播放 WAV、AAC 和 MP3；Linux 使用 GStreamer。`cx.Env().CanPlayAudio()` 说明能否播放。
- 浏览器要等用户按下某处后才能出声：先加载，再在按下时播放。

### 带鉴权或可寻址的音源

原生平台可用 `github.com/nsgo-dev/nsgo/audio/stream` 的 `stream.Open`，把返回的 `Input.Source` 传给 `audio.NewPlayer`。传入带 `Headers` 的 HTTP `URI`，或提供每次请求都新打开可寻址读取器的 `OpenReader`，例如用 [`cx.OpenAsset`](files.md) 打开随包资源。使用读取器时，让 `Name` 带上音频扩展名，并让读取操作响应上下文取消。播放器关闭后关闭输入，也可取消其上下文。Android 需启用 `android.loopback_cleartext: true`。Web 和小程序返回 `stream.ErrUnsupported`。

## 循环播放

`audio.Voice.Loop` 让音效循环，Voice 的 `LoopStart` 和 `LoopEnd` 则只循环其中这一段，比如在 AAC 或 MP3 编码器补的静音之前循环的音效。带前奏的音乐，设置 `audio.PlayerOptions.LoopStart` 并调用 `SetLoop(true)`：之后每一遍从那里开始。`LoopEnd` 让每一遍提前结束，比如在编码器补了静音的 AAC 或 MP3 音乐真正的结尾处。大多数平台无缝循环。

## 音频定时

`audio.Now(cx)` 是音频时钟。在 `audio.CanSchedule(cx)` 为 true 的平台（Apple 平台、Linux、Web）上，`Voice.StartAt` 在精确的时间开始播放。`audio.OutputLatency` 报告输出延迟。

## 音效限制

默认每个音效最长 5 秒、8 MiB，最多 64 个音效、32 个同时播放。加载前用 `audio.SetSoundLimits` 调高。

## 替换音效

`Sound.Replace` 给已加载的音效换上别的音频，持有它的代码都不用改，比如游戏在素材文件变化时重新加载：

```go
click.Replace(audio.Source{URI: "/path/to/click.wav"}, func(err error) {
	if err != nil {
		log.Print(err) // the sound keeps the audio it had
	}
})
```

- 即使文件或 URL 与原来相同，也会重新读取。新音频解码完成后，下一次 `Play` 播放它；正在播放的（包括循环的）用旧音频播完，但在 `Play` 不返回可用句柄的平台上会随替换停止。想立即切换，就先 `Stop` 再 `Play`。
- `Duration` 变为新音频的长度，每次 `Play` 的区间也以它为准：`Offset` 超出结尾时，不循环的播放不出声；`LoopEnd` 超出时在结尾处循环；`LoopStart` 超出时从开头循环。
- 只有这个 `Sound` 改变，从同一来源加载的其他 `Sound` 不变。
- 两次替换重叠时，后一次生效，前一次以 `audio.Superseded` 失败；期间关闭音效，则以 `audio.Closed` 失败。
- 新旧音频同时在内存中时，都计入[音效限制](#音效限制)。

## 拉取 PCM 音频与语音通话路由

`audio.NewOutput` 播放应用生成的 Float32 采样，比如来自解码器、合成器或 WebRTC 语音轨道。它的 `Render` 函数在音频线程上运行：请尽快填满缓冲区，不要阻塞或分配内存。

- 通过 `OutputConfig.Session` 设置平台音频会话（`core.AudioSessionDefault`、`core.AudioSessionMixWithOthers`、用于 iOS 后台播放的 `core.AudioSessionPlayback`，以及用于双向语音通话与回声消除的 `core.AudioSessionVoiceChat`）。
- 通过 `OutputConfig.Device` 指定 `audio.OutputDevices(cx)` 列出的输出设备而不修改系统默认设备（支持 macOS、Windows、Linux、Android 和支持 `AudioContext.setSinkId` 的浏览器）。`audio.OnOutputDevicesChange(cx, fn)` 监听热插拔，`audio.SetOutputDevice(cx, id)` 可为音效与播放器（包括正在播放的）指定输出设备；视频和未设 `Device` 的输出仍使用系统默认设备。
- 在 iOS 和 Android 上，调用 `audio.SetOutputRoute(cx, route)`（`audio.OutputRouteDefault`、`audio.OutputRouteSpeaker`、`audio.OutputRouteEarpiece`、`audio.OutputRouteBluetooth`）切换语音通话输出路由。扬声器只代替听筒：已连接的耳机优先。其他平台返回 `audio.ErrRouteUnsupported`。

`audio/sequence` 为同一个 `audio.Output` 准备当前曲目和下一首的立体声 PCM。将 `OutputConfig.Render` 设为 `Mixer.Render`，通过 `Mixer.Set` 选择无缝接续或指定交叉淡化帧数，最长为任一曲目的一半（交叉淡化需要当前曲目已知 `Source.Frames`；为 0 时会退化为无缝接续）。对照 `Track.EnteredFrame`（交叉淡化时落在淡化结束处）和 `Output.Position()` 更新当前曲目；最后一首播完后请暂停输出，以免后续渲染持续计入 underrun。`sequence.WAV` 可从可寻址的 WAV 读取器创建音源，重采样采用无低通滤波的线性插值。

## 选择麦克风

`microphone.Devices()` 在 macOS、Windows、Linux、Android 和 Web 上列出输入设备，`RecordOptions.Device` 或 `microphone.CaptureFrom(device, rate, samples)` 指定从哪个录音，`WatchDevices` 监听设备热插拔和默认设备变化：

```go
stop := microphone.WatchDevices(func() {
	inputs := microphone.Devices()
	cx.Post(func() { setInputs(inputs) })
})
cx.Cleanup(stop)
```

`microphone.Capture` 和 `microphone.CaptureFrom` 在 macOS、iOS、Windows、Linux、Android（经由运行时桥接的有界丢头队列）和 Web（`getUserMedia` + `AudioWorklet`，不支持时回退 `ScriptProcessorNode`）上输出 16 位单声道 PCM。iOS 不提供按设备的输入列表（由会话统一管理）。

## 全双工语音 I/O（实验性）

实时语音通话（WebRTC、LiveKit、VoIP 或语音助手）可使用 `github.com/nsgo-dev/nsgo/audio/voice` 打开同步全双工 Float32 PCM 会话，在 Tier 1 平台（macOS、iOS、Android、Windows、Linux 和 Web）上启用系统级回声消除（AEC）、降噪（NS）和自动增益控制（AGC）：

```go
sess, err := voice.Open(cx, voice.Config{
	SampleRate:  48000,
	OnCapture:   func(samples []float32) { /* 发送上行 PCM */ },
	OnRender:    func(buf []float32) int { /* 填充下行 PCM */ return len(buf) },
	OnInterrupt: func(err error) { /* 被系统打断并暂停；可调用 sess.Start() 恢复 */ },
})
if err == nil {
	defer sess.Close()
	fmt := sess.Format() // 协商后的采样率/声道/帧长以及实际启用的 fmt.Processing.{EchoCancellation,NoiseSuppression,AutoGainControl}
	_ = sess.Start()
}
```

- `voice.Open` 默认请求系统 3A（可通过 `DisableEchoCancellation`、`DisableNoiseSuppression`、`DisableAutoGainControl` 按需关闭），并通过 `Session.Format().Processing` 如实报告实际生效的处理器。系统未提供 3A 时（如未安装 GStreamer `webrtcdsp` 的 Linux、不支持 Communications AEC APO 的 Windows，或 `AudioEffect.isAvailable()` 为 false 的 Android 机型）会自动回退为原始全双工并将对应标志置为 `false`，便于应用按需启用软件 3A。
- `Session.SetMuted(true)` 静音上行采集，同时保持下行播放与 AEC 参考流收敛；`Session.SetOutputRoute(route)` 在 iOS 和 Android 上切换语音通话输出路由（其他平台返回 `voice.ErrRouteUnsupported`）。
- 非 Tier 1 平台（tvOS、watchOS、终端、小程序、小游戏、HarmonyOS）返回 `voice.ErrUnsupported`。无头测试可通过 `nsgotest.App.EmitVoiceCapture`、`PullVoiceRender`、`SetVoiceProcessing`、`InterruptVoice` 和 `ChangeVoiceRoute` 驱动。

## 正在播放

`cx.SetNowPlaying` 在 macOS 控制中心、iOS 与 tvOS 的“正在播放”（锁屏与控制中心）、Windows 系统媒体控件、Linux 的 MPRIS 桌面媒体控件、Android 媒体控件以及浏览器的 Media Session 控件中显示当前曲目的标题、封面、进度和速度。用 `cx.OnMediaCommand` 处理应用发布的媒体命令，用 `cx.ClearNowPlaying()` 移除会话。`cx.Env().CanShowNowPlaying()` 报告平台是否支持。在 iOS 上，需要声明 `UIBackgroundModes: [audio]` 并持有 `core.AudioSessionPlayback` 音频会话，以在后台保持播放和锁屏控制。

## 语音识别

`cx.StartSpeech` 用系统的识别器把语音转成文字，支持 macOS、iOS、Android、Windows 和部分浏览器。请声明麦克风和语音识别权限。

```go
session, err := cx.StartSpeech(core.SpeechOptions{
	Lang:    "zh-CN",
	Interim: true,
	OnResult: func(text string, final bool) {
		transcript.Set(text)
	},
})
if err == nil {
	defer session.Stop()
}
```

## 朗读文本

`cx.Speak` 朗读文字。新的 `Speak` 或 `cx.StopSpeaking` 会打断它。

```go
cx.Speak("おはようございます", core.Voice{Lang: "ja-JP", Rate: 0.8}, func(stopped bool, err error) {
	speaking.Set(false)
})
```

- `Rate` 和 `Pitch` 的范围是 0.5 到 2。
- `cx.Voices("ja", ...)` 列出已安装的语音。
- `cx.Env().CanSpeak()` 说明平台能否朗读。小程序只有微信能朗读，需要[插件](building/mini-programs.md#须知)。

## 视频帧

`core.ExtractVideoFrame` 用平台自带的解码器解码本地视频文件的一帧静帧，不需要视图，可以在任意 goroutine 上调用；macOS、iOS、tvOS、Windows、Linux 和 Android 支持解码，其它平台返回 `core.ErrVideoFrameUnsupported`：

```go
frame, err := core.ExtractVideoFrame(ctx, path, core.VideoFrameOptions{At: time.Second, MaxEdge: 512})
if err == nil {
	thumbnail.Set(frame.Image)
}
```

- `At` 是帧的位置，小于等于零取第一帧，超过结尾取最后一帧；`MaxEdge` 限制图片长边的像素数，为零保持视频原本尺寸。
- `VideoFrame` 包含摆正后的 `Image`、被 `MaxEdge` 缩放前的显示 `Width` 和 `Height`，以及视频的 `Duration`（未知时为 0）。
- 没有可解码视频的文件返回 `core.ErrNoVideoFrame`。
