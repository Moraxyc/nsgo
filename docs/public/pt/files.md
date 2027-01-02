---
title: Arquivos e armazenamento
description: Escolha e salve arquivos e fotos, leia recursos embutidos, armazene dados, sincronize pela nuvem e guarde segredos.
group: Recursos de plataforma
order: 65
---

## Fotos e arquivos

`cx.PickImages` mostra o seletor de fotos do sistema:

```go
cx.PickImages(core.PickOptions{Limit: 1, MaxDimension: 2048}, func(files []core.PickedFile) {
	if len(files) == 1 {
		avatar.Set(files[0].Data)
	}
})
```

- `cx.TakePhoto` abre a câmera; `cx.Env().CanTakePhoto` diz se existe uma.
- `cx.ScanCode` lê um QR code ou código de barras; trate o texto dele como não confiável. Precisa de `NSCameraUsageDescription` e da permissão `CAMERA` do Android.
- `cx.PickFiles` escolhe arquivos, `cx.PickDirectories` escolhe pastas, e `cx.SaveFile` mostra um diálogo de salvar. `SaveOptions.Accept` pode recusar um destino antes de escrever.
- Com `Multiple`, `PickFiles`, `PickMedia` e `PickDirectories` devolvem tudo o que o usuário escolheu, a menos que você defina um `Limit`. `PickImages` mantém cada imagem na memória, então para em `core.MaxPicked` (100), a menos que `Limit` diga outra coisa. A maioria dos diálogos do sistema deixa escolher mais do que o limite: `OnOverLimit` então informa quantos foram escolhidos, antes de `done` receber os primeiros. Os seletores de alguns sistemas têm um limite próprio, como 500 no HarmonyOS e 100 em miniprogramas.
- `PickDirectoriesOptions.Persist` mantém o acesso a uma pasta entre execuções: salve seu `Token` e depois reabra com `cx.OpenDirectory`.
- `PickDirectoriesOptions.Write` permite que o app escreva na pasta com `Create`, `Mkdir`, `Rename` e `Remove` do `Directory`, inclusive no Android, onde a pasta não tem `Path`; lá, chame-os fora da goroutine do app e renomeie apenas dentro da mesma pasta. Sem `Write` eles falham com `fs.ErrPermission`, e a web não consegue escrever em uma pasta.
- No Android, uma pasta pode conter arquivos cujo provedor não informa o tamanho, como alguns na nuvem: `Size()` do `fs.FileInfo` deles é -1, e 0 só para um arquivo vazio. Deixe um arquivo assim fora de um total ou mostre o progresso dele sem total.
- `cx.PickScreenColor` escolhe uma cor de qualquer lugar da tela.

Os testes respondem aos seletores no lugar da interface do sistema, com `app.PickImages`, `app.PickFiles` e afins.

### Salvar fotos

`mobile.SavePhoto` adiciona uma imagem à fototeca no iOS e Android. O iOS precisa de `NSPhotoLibraryAddUsageDescription`. Em desktops, use `cx.SaveFile`.

### Recursos embutidos

Arquivos em `resources/` vão junto com o app. Leia um com `cx.ReadAsset("asset:maps/level.bin", done)`; um arquivo ausente dá `core.ErrAssetNotFound`.

Arquivos ocultos e arquivos que parecem credenciais, como `*.pem` ou `credentials.json`, são recusados no empacotamento. Liste um arquivo seguro explicitamente:

```yaml
build:
  allow_resources:
    - resources/.well-known/
    - resources/certs/public-ca.pem
```

## Armazenamento

`cx.Storage()` guarda strings por chave, no dispositivo:

```go
store := cx.Storage()
if tab, ok := store.GetItem("tab"); ok {
	selected.Set(tab)
}
if err := store.SetItem("tab", "library"); err != nil {
	log.Printf("settings could not be saved: %v", err)
}
```

- As leituras seguem as mudanças. `SetItem` falha quando um valor faria o armazenamento crescer além da cota, 5 MiB por padrão.
- `cx.DataDir()` e `cx.CacheDir()` guardam arquivos maiores; `cx.LogsDir()` guarda logs.
- Na web, o armazenamento é o `localStorage`; defina [`web.storage: indexeddb`](web.md#armazenamento-web) para mais.
- O armazenamento não é criptografado: guarde tokens em [segredos](#segredos).

### As pastas do usuário

`desktop.UserDir` retorna a pasta Documentos, Downloads, Mesa, Imagens, Músicas ou Vídeos em desktops. Nos demais, ele falha, e o app pede com um seletor:

```go
dir, err := desktop.UserDir(cx, desktop.DownloadsDir)
if err != nil {
	dir = cx.DataDir()
}
```

### Relatórios de falhas

Builds de release guardam os traces de falhas. `cx.CrashReports()` os lista na próxima execução; `Open()` lê um e `Acknowledge()` o apaga.

## Espaço em disco

`cx.DiskSpace` informa o espaço total e disponível. Builds Apple precisam declarar um motivo em `apple.privacy.accessed_apis` ([motivos da Apple](https://developer.apple.com/documentation/bundleresources/app-privacy-configuration/nsprivacyaccessedapitypes/nsprivacyaccessedapitype)).

## Armazenamento em nuvem

O pacote `cloud` sincroniza pequenas entradas e arquivos entre dispositivos, com iCloud nas plataformas Apple e Play Games Saved Games no Android:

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

Ative o iCloud no `nsgo.yaml`; o perfil de assinatura precisa permitir:

```yaml
cloud:
  kv_store: true
  containers:
    - iCloud.com.example.myapp
```

Sem backend, como no Windows, Linux e na web, as chamadas retornam `cloud.ErrUnavailable`. Na Steam, o Auto-Cloud sincroniza `cx.DataDir()` sem código.

## Segredos

`cx.Secrets()` guarda tokens e senhas no armazenamento seguro do sistema. As chamadas podem demorar, então execute-as em uma goroutine:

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

| Plataforma | Onde um segredo é guardado |
| --- | --- |
| macOS | Uma senha genérica do keychain de login: `kSecAttrService` é o serviço, `kSecAttrAccount` a conta |
| iOS, tvOS, watchOS | Uma senha genérica do keychain, da mesma forma |
| Windows | Uma credencial genérica do Gerenciador de Credenciais cujo destino é `service/account`, com no máximo 2560 bytes |
| Linux | Um item do Secret Service (GNOME Keyring, KWallet) com os atributos `service` e `account`; indisponível onde a sessão não executa nenhum ou ele não tem um chaveiro padrão |
| Android | Criptografado com uma chave AES do Android Keystore, nos arquivos privados do app, fora dos backups; as leituras também recorrem a valores que o `expo-secure-store` criptografou em suas `SharedPreferences` `SecureStore` |
| Miniprogramas do WeChat | Armazenamento criptografado pela plataforma (`wx.setStorage` / `wx.getStorage` com `encrypt: true`, biblioteca base 2.21.3+); indisponível em bibliotecas base mais antigas |
| Web, outros miniprogramas | Indisponível (`core.ErrSecretsUnavailable`): os navegadores não têm um store de segredos do cliente protegido pelo SO (mantenha as sessões web em cookies `HttpOnly` definidos pelo servidor), e os miniprogramas do QQ, Alipay e Douyin não têm armazenamento criptografado |

Vindo de outro framework? Defina `Service`, e `AccessGroup` na Apple, para ler os itens que ele escreveu:

```go
s := cx.Secrets()
s.Service = "app:no-auth" // the service an earlier build used
s.Accessible = core.SecretAfterFirstUnlockThisDeviceOnly
err := s.Set("refresh-token", token)
```

Os testes guardam segredos na memória, em `app.Secrets`.
