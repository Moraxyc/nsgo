---
title: Live Activity
description: Ikuti sesuatu secara langsung di Layar Kunci, di Dynamic Island, dan sebagai Live Update Android.
group: Fitur platform
order: 75
---

Live Activity mengikuti sesuatu yang sedang terjadi, seperti pengiriman atau timer: di Layar Kunci dan Dynamic Island iPhone (iOS 16.1+), sebagai Live Update di Android 16, atau notifikasi berkelanjutan di Android lama.

## Mengaktifkan

```yaml
live_activities:
  enabled: true
  # frequent_updates: true   # iOS: more updates than the system's budget, as the user allows
  # push: false              # iOS: only the app updates its activities, no server does, so nsgo sign leaves the push capability out
```

## Memulai, memperbarui, dan mengakhiri

```go
a, err := widget.StartActivity("delivery", widget.ActivityContent{
	Title: "Your order", Body: "On its way", Symbol: "box.truck.fill",
	Timer: arrival, ShowProgress: true, Progress: 0.4,
	Actions: []widget.ActivityAction{{ID: "pause", Title: "Pause", Symbol: "pause.fill"}},
})
if err != nil {
	return
}
a.Update(widget.ActivityContent{Title: "Your order", Body: "Arrived", Status: "Now"})
a.End(nil, widget.DismissAt(time.Now().Add(2*time.Hour)))
```

- `Update` mengubah yang ditampilkannya; `Alert` juga memberi tahu pengguna.
- `End` mengakhirinya; `Dismissal` menentukan kapan ia meninggalkan Layar Kunci, dalam empat jam.
- `widget.Activities` mendaftar yang sedang berjalan; `widget.ActivitiesEnabled` memberi tahu apakah pengguna mengizinkannya.
- Konten paling besar 4 KB, dan sistem mengakhiri aktivitas setelah delapan jam.
- Di Android, minta izin notifikasi lebih dulu.

## Yang ditampilkan

Kedua platform menampilkan judul, isi, status atau timer, kemajuan, hingga tiga aksi, dan warna aksen. Android menampilkan ikon aplikasi sebagai ganti `Symbol`, dan tanpa ikon pada aksi. Di iOS, view dari `widget` bisa menggantikan bagian Layar Kunci dan Dynamic Island:

```go
widget.ActivityContent{
	Title: "Order 412", Body: "On its way", Status: "8 min", Symbol: "box.truck.fill",
	Tint: widget.RGB(0x30d158), ShowProgress: true, Progress: 0.4,
	Trailing: widget.Text{Content: "8 min", Style: widget.Style{FontSize: 34, FontWeight: core.FontWeightBold}},
}
```

`URL` membuka aplikasi saat diketuk.

## Tekanan

`widget.OnAction` menangani tekanan aksi tanpa membuka aplikasi. Daftarkan di `main`, sebelum `nsgo.Run`, karena sistem bisa memulai aplikasi di latar belakang:

```go
func main() {
	widget.OnAction(func(p widget.ActivityPress) {
		if p.Action == "pause" {
			p.Activity.Update(paused)
		}
	})
	nsgo.Run(Root)
}
```

`widget.Button{Action: "pause"}` di dalam view aktivitas melakukan hal yang sama di iOS 17 atau lebih baru.

## Pembaruan push

Untuk memperbarui dari server Anda, mulai dengan `widget.ActivityOptions{Push: true}`, kirim token dari `widget.OnPushToken` ke server, dan push pembaruan APNs `liveactivity` yang `content-state`-nya berasal dari:

```go
state, err := widget.ActivityState(content)  // the push's content-state
```

Push butuh entitlement notifikasi push. Lihat `examples/widgets` untuk aplikasi yang berfungsi.
