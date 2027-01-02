---
title: Archivos y almacenamiento
description: Elige y guarda archivos y fotos, lee recursos incluidos, almacena datos, sincroniza por la nube y guarda secretos.
group: Funciones de plataforma
order: 65
---

## Fotos y archivos

`cx.PickImages` muestra el selector de fotos del sistema:

```go
cx.PickImages(core.PickOptions{Limit: 1, MaxDimension: 2048}, func(files []core.PickedFile) {
	if len(files) == 1 {
		avatar.Set(files[0].Data)
	}
})
```

- `cx.TakePhoto` abre la cámara; `cx.Env().CanTakePhoto` dice si hay una.
- `cx.ScanCode` escanea un código QR o de barras; trata su texto como entrada no fiable. Necesita `NSCameraUsageDescription` y el permiso `CAMERA` de Android.
- `cx.PickFiles` elige archivos, `cx.PickDirectories` carpetas, y `cx.SaveFile` muestra un diálogo de guardado. `SaveOptions.Accept` puede rechazar un destino antes de escribir.
- Con `Multiple`, `PickFiles`, `PickMedia` y `PickDirectories` devuelven todo lo que eligió el usuario, salvo que fijes un `Limit`. `PickImages` mantiene cada imagen en memoria, así que se detiene en `core.MaxPicked` (100) salvo que `Limit` diga otra cosa. La mayoría de los diálogos del sistema permiten elegir más que el límite: `OnOverLimit` te dice entonces cuántos eligió, antes de que `done` reciba los primeros. Los selectores de algunos sistemas tienen su propio límite, como 500 en HarmonyOS y 100 en los miniprogramas.
- `PickDirectoriesOptions.Persist` mantiene el acceso a una carpeta entre ejecuciones: guarda su `Token` y vuelve a abrirla con `cx.OpenDirectory`.
- `PickDirectoriesOptions.Write` permite a la app escribir en la carpeta con `Create`, `Mkdir`, `Rename` y `Remove` del `Directory`, también en Android, donde la carpeta no tiene `Path`; allí, llámalos fuera de la goroutine de la app y renombra solo dentro de una misma carpeta. Sin `Write` fallan con `fs.ErrPermission`, y la web no puede escribir en una carpeta.
- En Android una carpeta puede contener archivos cuyo proveedor no dice cuánto ocupan, como algunos en la nube: `Size()` de su `fs.FileInfo` es -1, y 0 solo en un archivo vacío. Deja ese archivo fuera de un total o muestra su progreso sin él.
- `cx.PickScreenColor` toma un color de cualquier parte de la pantalla.

Las pruebas responden a los selectores en lugar de la interfaz del sistema, mediante `app.PickImages`, `app.PickFiles` y similares.

### Guardar fotos

`mobile.SavePhoto` añade una imagen a la fototeca en iOS y Android. iOS necesita `NSPhotoLibraryAddUsageDescription`. En escritorio, usa `cx.SaveFile`.

### Recursos incluidos

Los archivos de `resources/` se distribuyen con la app. Lee uno con `cx.ReadAsset("asset:maps/level.bin", done)`; un archivo que falta da `core.ErrAssetNotFound`.

Los archivos ocultos y los que parecen credenciales, como `*.pem` o `credentials.json`, se rechazan al empaquetar. Lista uno seguro de forma explícita:

```yaml
build:
  allow_resources:
    - resources/.well-known/
    - resources/certs/public-ca.pem
```

## Almacenamiento

`cx.Storage()` guarda cadenas por clave, en el dispositivo:

```go
store := cx.Storage()
if tab, ok := store.GetItem("tab"); ok {
	selected.Set(tab)
}
if err := store.SetItem("tab", "library"); err != nil {
	log.Printf("settings could not be saved: %v", err)
}
```

- Las lecturas siguen los cambios. `SetItem` falla cuando un valor haría crecer el almacenamiento por encima de la cuota, 5 MiB por defecto.
- `cx.DataDir()` y `cx.CacheDir()` guardan archivos más grandes; `cx.LogsDir()` guarda registros.
- En la web, el almacenamiento es `localStorage`; pon [`web.storage: indexeddb`](web.md#almacenamiento-web) para más.
- El almacenamiento no está cifrado: guarda los tokens en [secretos](#secretos).

### Las carpetas del usuario

`desktop.UserDir` devuelve la carpeta Documentos, Descargas, Escritorio, Imágenes, Música o Vídeos en escritorio. En otros sitios falla, y la app pregunta con un selector:

```go
dir, err := desktop.UserDir(cx, desktop.DownloadsDir)
if err != nil {
	dir = cx.DataDir()
}
```

### Informes de fallos

Las compilaciones de publicación guardan las trazas de fallos. `cx.CrashReports()` las lista en el siguiente arranque; `Open()` lee una y `Acknowledge()` la borra.

## Espacio en disco

`cx.DiskSpace` informa del espacio total y disponible. Las compilaciones de Apple deben declarar un motivo en `apple.privacy.accessed_apis` ([motivos de Apple](https://developer.apple.com/documentation/bundleresources/app-privacy-configuration/nsprivacyaccessedapitypes/nsprivacyaccessedapitype)).

## Almacenamiento en la nube

El paquete `cloud` sincroniza entradas pequeñas y archivos entre dispositivos, con iCloud en plataformas Apple y las partidas guardadas de Play Juegos en Android:

```go
if cx.Env().CanUseCloudStorage() {
	cloud.WriteFile(cx, "saves/slot1.sav", saveBytes, func(err error) {
		if err != nil {
			status.Set(err.Error())
		}
	})
}

cloud.WatchChanges(cx, func(ev cloud.ChangeEvent) {
	reload(ev.Keys, ev.Files)
})

cloud.OnConflict(cx, func(c cloud.Conflict) {
	_ = c.Resolve(mergeSaves(c.Local, c.Remote))
})
```

Activa iCloud en `nsgo.yaml`; el perfil de firma debe permitirlo:

```yaml
cloud:
  kv_store: true
  containers:
    - iCloud.com.example.myapp
```

Sin backend, como en Windows, Linux y la web, las llamadas devuelven `cloud.ErrUnavailable`. En Steam, Auto-Cloud sincroniza `cx.DataDir()` sin código.

## Secretos

`cx.Secrets()` guarda tokens y contraseñas en el almacén seguro del sistema. Las llamadas pueden esperar, así que ejecútalas en una goroutine:

```go
secrets := cx.Secrets()
go func() {
	token, ok, err := secrets.Get("refresh-token")
	cx.Post(func() {
		if err == nil && ok {
			login(token)
		}
	})
}()
```

| Plataforma | Dónde se guarda un secreto |
| --- | --- |
| macOS | Una contraseña genérica del llavero de inicio de sesión: `kSecAttrService` es el servicio, `kSecAttrAccount` la cuenta |
| iOS, tvOS, watchOS | Una contraseña genérica del llavero, de la misma manera |
| Windows | Una credencial genérica del Administrador de credenciales cuyo destino es `service/account`, de 2560 bytes como máximo |
| Linux | Un elemento del Secret Service (GNOME Keyring, KWallet) con los atributos `service` y `account`; no disponible donde la sesión no ejecuta ninguno o este no tiene un llavero predeterminado |
| Android | Cifrado con una clave AES del Android Keystore, en los archivos privados de la aplicación, fuera de las copias de seguridad; las lecturas también recurren a los valores que `expo-secure-store` cifró en sus `SharedPreferences` de `SecureStore` |
| Miniprogramas de WeChat | Almacenamiento cifrado por la plataforma (`wx.setStorage` / `wx.getStorage` con `encrypt: true`, biblioteca base 2.21.3+); no disponible en bibliotecas base anteriores |
| Web, otros miniprogramas | No disponible (`core.ErrSecretsUnavailable`): los navegadores no tienen un almacén de secretos de cliente protegido por el sistema operativo (guarda las sesiones web en cookies `HttpOnly` establecidas por el servidor), y los miniprogramas de QQ, Alipay y Douyin carecen de almacenamiento cifrado |

¿Vienes de otro framework? Establece `Service`, y en Apple `AccessGroup`, para leer los elementos que escribió:

```go
s := cx.Secrets()
s.Service = "app:no-auth" // the service an earlier build used
s.Accessible = core.SecretAfterFirstUnlockThisDeviceOnly
err := s.Set("refresh-token", token)
```

Las pruebas guardan los secretos en memoria, en `app.Secrets`.
