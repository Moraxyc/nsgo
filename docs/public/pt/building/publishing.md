---
title: Publicação e atualizações
description: Publique no GitHub e no itch.io, e deixe os apps se atualizarem por canais e lançamentos graduais.
group: Compilação e publicação
order: 86
---

## Publicar no GitHub

Um build de desktop escreve `install.sh` e `install.ps1` em `dist/releases`, que instalam a partir do repositório GitHub de `release.github`, ou do remoto Git `origin`. Envie os arquivos do release:

```sh
gh release create v1.2.0 dist/releases/*.*
```

Os usuários então instalam ou atualizam com uma linha, que o build mostra:

```sh
curl -fsSL https://github.com/me/hello/releases/latest/download/install.sh | sh    # macOS and Linux
```

```powershell
irm https://github.com/me/hello/releases/latest/download/install.ps1 | iex         # Windows
```

Os scripts verificam os checksums e usam a imagem de disco, o gerenciador de pacotes do Linux ou o instalador silencioso do Windows. `HELLO_VERSION=1.1.0` (o nome do seu app em maiúsculas) escolhe um release. Os scripts cobrem todos os sistemas de desktop em `build.targets`; se várias máquinas compilam cada uma uma parte com `-target`, basta enviar os scripts de qualquer uma delas.

## Publicar no itch.io

```yaml
itch:
  project: example/my-game
  channels:
    macos_arm64: osx-arm64-beta
```

Com `BUTLER_API_KEY` definido, compile e envie:

```sh
nsgo build -channel none -installers=false -target web,macos_arm64
nsgo publish itch -target web,macos_arm64
```

Depois do primeiro envio web, defina o tipo de jogo como HTML no itch.io ([Butler](https://itch.io/docs/butler/pushing.html)).

## Atualizações

`updates` faz o app se atualizar sozinho, do jeito de cada plataforma:

```yaml
updates:
  key: zE0hx2FZwwHy6X7LbEP3GjTTE3KWfCAp5gsaBysC+vg=  # the public key nsgo keygen prints
  # channel: store                    # direct, store, steam or none; direct by default with a key, none without
  # feed: https://example.com/hello/  # where the release manifest and installers are; by default the latest GitHub release
  # mirrors: [https://mirror.example/]  # tried before the feed on Linux, Windows, macOS and Android
  # automatic: false                  # check only when asked; true by default
  # automatic_downloads: true          # download updates on their own; false by default
  # legacy_appcasts: false            # stop writing the appcasts apps built with NSGo 0.6 update through; true by default
```

1. Execute `nsgo keygen` (ou `nsgo keygen -hybrid` para um par pós-quântico ML-DSA-65 e Ed25519). Faça commit da chave pública como `updates.key`; guarde a secreta em `NSGO_UPDATES_KEY` onde os releases são compilados, como um secret de CI.
2. Com `NSGO_UPDATES_KEY`, cada build direto assina seus instaladores e escreve `nsgo-update.yaml`, um manifesto assinado com os pacotes de todos os destinos, que o Linux, o Windows, o macOS e o Android leem. Ele também escreve `appcast-<target>.xml`, o feed pelo qual se atualizam as cópias compiladas com o NSGo 0.6; defina `legacy_appcasts: false` quando seus usuários tiverem migrado. Envie-os com os instaladores. Substituir um instalador ou APK remove os feeds antigos e as respectivas somas de verificação desse destino. Os canais do Windows compartilham o mesmo instalador, por isso use um diretório de saída para cada canal.
3. `-release-notes notes.md` adiciona [notas de versão](#notas-de-versão), que o aviso de atualização mostra.

| Plataforma | Como atualiza |
| --- | --- |
| macOS | O app baixa e verifica a nova imagem de disco, confere se o app dentro dela é assinado pela mesma equipe e se substitui ao sair; o menu do app ganha Buscar Atualizações…. Um app que não pode ser substituído, como um numa pasta sem permissão de escrita, abre a página da versão |
| Windows | O app baixa e verifica o novo instalador e o executa em silêncio ao reiniciar; uma cópia portátil substitui seu executável |
| Linux, Android | O app baixa e verifica o pacote, e o instala com o consentimento do usuário |
| iOS | A App Store o atualiza |
| Web | `updater.Check` oferece recarregar uma nova versão |

### Verificar uma versão de distribuição direta

Antes de mesclar os feeds ou enviar os arquivos, verifique uma única versão `direct` offline. O comando verifica as assinaturas dos instaladores com `updates.key`, as URLs e as somas de verificação SHA-256. Também verifica a assinatura de `nsgo-update.yaml` e o tamanho de cada pacote. Se faltar um arquivo ou uma assinatura, a verificação falha.

Com `-json`, mesmo opções ou configurações de projeto inválidas geram um relatório na saída padrão com `passed: false` e `errors`.

```sh
nsgo publish preflight updates -target macos_universal,windows_x64 -channel direct -installers \
  -version 1.2.0 -build-number 12 -previous-build 11 -json
```

Use os mesmos valores de `nsgo build`, incluindo `-name`, `-id`, `-output` e `-release-channel` se definidos. Por padrão, o comando verifica os alvos de `build.targets` que geram appcasts. Cada alvo indicado com `-target` é obrigatório, a menos que o mesmo comando exclua seu sistema com `-skip-installers`. `skipped` lista os alvos ignorados. A verificação falha se não restar nenhum alvo. Com `-previous-build`, o número da compilação deve aumentar ou, na ausência dele, a versão.

Use o mesmo `-phased-rollout` da compilação para verificar o intervalo. `-phased-rollout 0` exige a liberação imediata para todos. `-manifest feed/nsgo-update.yaml` verifica a versão dentro de um [feed](#feeds-de-vários-canais-de-release) em vez do seu próprio manifesto.

### Assinar pacotes compilados em outro lugar

`nsgo sign updates` escreve e assina `nsgo-update.yaml` para pacotes que o `nsgo build` não gerou, como os de um build com Nix, com as chaves em `NSGO_UPDATES_KEY`:

```sh
nsgo sign updates -o dist/nsgo-update.yaml -version 1.2.0 -build-number 12 \
  linux_x64=dist/hello.deb windows_x64:exe=dist/hello.exe
```

- Mantenha os pacotes na pasta do manifesto: ele os lista por caminhos relativos, então um espelho da pasta serve tudo.
- O nome do arquivo indica o tipo de cada pacote; quando não indicar, escreva-o depois do destino: `dmg`, `zip`, `setup`, `exe`, `deb`, `pacman`, `appimage` ou `apk`.
- Um manifesto que já esteja em `-o` é a base: um destino listado substitui seus pacotes, e outro manifesto passado como argumento acrescenta seus destinos, como precisam máquinas que compilaram destinos diferentes.
- `-patch-from previous/nsgo-update.yaml` indica o manifesto de uma versão anterior, ao lado dos pacotes dela: para cada AppImage, executável portátil e APK, escreve um patch a partir do pacote dessa versão ao lado do novo (`PACOTE.from-VERSAO.patch`) e o lista. Envie os patches com os pacotes: uma cópia instalada a partir daquele pacote baixa só o patch, e qualquer outra o pacote inteiro.
- `NSGO_UPDATES_KEY` pode conter várias chaves secretas separadas por espaços, e cada uma assina. Rodar o comando de novo com outra chave acrescenta a assinatura dela, para trocar de chave ou migrar para uma híbrida.

### Feeds de vários canais de release

Canais de release são peças de montar: o NSGo não nomeia nenhum além do fluxo padrão e não decide onde eles ficam hospedados. `nsgo sign feed` junta manifestos de versão num único feed assinado que lista a versão mais recente de cada canal, para manter um feed de todos os canais, ou um por canal, em qualquer servidor:

```sh
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://example.com/downloads/1.3.0-beta.1/nsgo-update.yaml
```

- Uma versão do mesmo canal e número de build substitui a do feed. Cada canal mantém sua versão mais recente, ou `-keep N`, e descarta as mais antigas. Os usuários recebem apenas a mais recente.
- Um feed que já esteja em `-o` é a base. Cada manifesto precisa estar assinado por uma chave de `NSGO_UPDATES_KEY`, que assina o resultado.
- `MANIFEST=URL` diz onde esse manifesto é servido, para que seus pacotes sejam baixados de lá quando não estiverem ao lado do feed.

O Linux, o Windows, o macOS e o Android leem o feed `nsgo-update.yaml` em `updates.feed` e escolhem a versão mais recente do canal do usuário ou do fluxo padrão. Quais canais existem e qual inclui qual é [configurado](#configurar-em-tempo-de-execução) pelo app.

Uma organização possível no GitHub, como exemplo: deixe o feed ao lado da última versão estável, servida por `releases/latest/download/`, e aponte para os pacotes das pré-versões por URL absoluta.

```sh
# Uma beta publicada como pré-versão: adicione-a ao feed da última versão estável.
gh release download v1.2.0 -p nsgo-update.yaml -D feed
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.3.0-beta.1/nsgo-update.yaml
gh release upload v1.2.0 feed/nsgo-update.yaml --clobber

# Uma versão estável: leve o feed anterior para o manifesto da nova versão antes de enviá-la.
gh release download v1.2.0 -p nsgo-update.yaml -D previous
nsgo sign feed -o dist/releases/nsgo-update.yaml \
  previous/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.2.0/nsgo-update.yaml
```

### Notas de versão

As notas de versão são Markdown. Indique as notas padrão, que todo idioma sem as suas mostra, e depois cada tradução com a sua [tag de idioma](../localization.md), como `zh-Hans`:

```sh
nsgo build -release-notes notes.md -release-notes zh-Hans=notes.zh-Hans.md -release-notes ja=notes.ja.md
```

- Notas de até 4 KB ficam em `nsgo-update.yaml`. As mais longas vão para `nsgo-update-notes-<versão>.<idioma>.md` ao lado, que o manifesto assinado fixa: envie-as com ele. As notas de cada idioma podem ter até 64 KB.
- `nsgo sign updates` aceita o mesmo `-release-notes`.
- Um feed que mantém versões anteriores (`nsgo sign feed -keep N`) mantém as notas delas, para que um usuário várias versões atrás veja o que mudou em cada uma.
- O aviso de atualização mostra as notas de cada versão desde a do usuário, como texto simples, no idioma que o app mostra.

### Canais de release e lançamentos graduais

- `-release-channel beta` oferece um release só aos usuários que aderiram com `updater.SetChannel(cx, "beta")`. Mantenha um `feed` que junte os itens dos canais.
- `-phased-rollout 24h` alcança mais um sétimo dos usuários a cada dia; uma verificação manual o recebe na hora.

### Espelhos

O Linux, o Windows, o macOS e o Android leem `nsgo-update.yaml` e seus pacotes primeiro por `updates.mirrors`, cada um um prefixo https posto antes da URL completa, como `https://mirror.example/https://github.com/OWNER/REPO/releases/latest/download/nsgo-update.yaml`, e depois do próprio feed.

- A fonte que funcionou da última vez vem primeiro. Uma verificação dá a cada fonte uma parte do seu tempo, e um download que para em uma continua na seguinte.
- A assinatura do manifesto e o SHA-256 de cada pacote decidem o que é instalado, então um espelho pode falhar, mas não alterar uma atualização. Um manifesto mais antigo que um já aceito pelo app é recusado.
- `updater.SetMirrors(cx, list)` substitui a lista, por exemplo por fontes que o usuário escolheu; `nil` restaura a de `nsgo.yaml`. `updater.Mirrors(cx)` a informa.
- `updatehttp.Use(client)`, de `github.com/nsgo-dev/nsgo/updater/updatehttp`, envia essas requisições pelo `*http.Client` do próprio app, como um com o proxy do usuário. Só então o app vincula `net/http`.

### Canais

O canal decide quem atualiza o app. `-channel` substitui `updates.channel`:

| Canal | Para | Atualizações |
| --- | --- | --- |
| `direct` | GitHub, seu site, Homebrew e winget | O app se atualiza sozinho |
| `store` | Lojas de apps e Flathub | A loja ([pacotes de loja](stores.md)) |
| `steam` | Steam | O Steam ([depots](stores.md#depots-do-steam)) |
| `none` | Distribuições Linux e reempacotadores | Nada |

Nunca envie um build direto para uma loja. Releases diretos também escrevem um cask do Homebrew e um manifesto do winget em `dist/releases`. Um app instalado por uma loja, Flatpak, Nix, Scoop ou TestFlight deixa as atualizações com eles.

### Cópias no Linux

No Linux, o app verifica ao iniciar de onde veio sua cópia e, por padrão, só atualiza o que o NSGo publicou:

| Cópia | Por padrão |
| --- | --- |
| Um AppImage numa pasta em que o usuário pode escrever | Substitui a si mesmo |
| Um pacote `.deb` ou do Arch que o `nsgo build` fez para `direct` | Instala o próximo pelo apt (senão dpkg) ou pacman, ou oferece a página onde nenhum agente do polkit pode pedir a senha |
| Um executável que nada instalou, ou um AppImage somente leitura | Oferece a página da versão |
| Qualquer outro pacote: de uma distribuição, de um PPA ou do AUR, rpm, Nix, Guix, Homebrew, Flatpak ou Snap | Deixa com o seu gerenciador de pacotes |

O `nsgo build` marca seus pacotes direct nos metadados (`NSGo-Channel: direct`, `xdata = nsgo-channel=direct`), que um pacote refeito a partir dos arquivos da versão não traz, então quem empacota não muda nada. Para decidir você mesmo, defina uma política antes de `nsgo.Run`:

```go
updater.Configure(updater.Config{Policy: func(o updater.Origin) updater.Action {
	if o.Manager == "pacman" {
		return updater.ActionPackage // atualizar também builds do AUR
	}
	return updater.DefaultPolicy(o)
}})
```

Ela retorna `ActionPackage`, `ActionReplace`, `ActionPage` ou `ActionNone`: instalar o pacote, substituir o AppImage, oferecer a página ou deixar a cópia como está.

### Cópias no Windows

No Windows, uma cópia na pasta em que o instalador a instalou executa o instalador da próxima versão, que instala em silêncio e abre o app de novo quando os handlers `OnQuitRequest` do app o deixam sair; se um deles cancelar, o app continua rodando e o instalador instala quando o app fechar da próxima vez. `windows.portable: true` também publica só o executável, `<name>-<version>-windows-<arch>.exe`, para quem o executa onde o colocou:

| Cópia | Por padrão |
| --- | --- |
| Instalada pelo instalador, executado pelo usuário ou pelo winget | Executa o próximo instalador |
| O executável portátil, numa pasta em que o usuário pode escrever | Substitui a si mesmo e mantém o antigo como `<name>.exe.old` até a próxima abertura |
| Qualquer uma, numa pasta em que o usuário não pode escrever | Oferece a página da versão |
| Instalada pelo Scoop ou por um pacote MSIX, ou pelo winget como pacote portátil | Deixa as atualizações com eles |

O executável portátil leva seus avisos de licença dentro de si, então o pacote não pode ter mais nada: nem recursos, nem bibliotecas, nem comandos, nem `windows.command_line`. `updater.Origin` informa o instalador como `Manager: "setup"` e uma cópia portátil como `OriginPortable`, e a mesma `Policy` decide. `Manager` é `"winget"` quando o manifesto que o NSGo escreve executou o instalador ou o winget instalou um pacote portátil, e `"Scoop"` ou `"MSIX"` nas cópias deles. No macOS, o app instalado por um cask do Homebrew é um `OriginBundle` com `Manager: "Homebrew"`, que substitui a si mesmo como qualquer outro, já que o cask indica `auto_updates true`.

### Verificar pelo app

- `updater.Check(cx)` verifica agora, como o item de menu; `updater.CheckInBackground(cx)` só avisa quando há novidade; `updater.CheckDaily(cx)` no máximo uma vez por dia.
- `updater.Status(cx)` acompanha o estado, incluindo o progresso do download no Linux, Windows, macOS e Android.
- `updater.SetAutomaticChecks`, `updater.SetAutomaticDownloads` e `updater.SetChannel` guardam as escolhas do usuário.
- Com downloads automáticos, `updates.automatic_downloads`, uma verificação em segundo plano baixa uma nova versão sem perguntar: o Linux, o Windows e o macOS a instalam quando o app fecha, e o Android a oferece depois de baixada.
- `updater.CapabilityOf(cx)` diz como esta cópia se atualiza e, no Linux, no Windows e no macOS, de onde ela veio (`Origin`), sem requisição de rede.

Builds de desenvolvimento nunca se atualizam.

### Sua própria interface de atualização

`updater.Check` mostra os alertas do NSGo. Para mostrar os seus, use os mesmos passos:

```go
updater.Find(cx, false, func(u updater.Update) {
	if !u.Found() {
		return
	}
	// Mostre u.Version e as notas de u.Releases: cada versão desde a que está rodando.
	if u.Size == 0 {
		cx.OpenURL(u.Page, nil) // esta cópia não consegue instalá-la sozinha
		return
	}
	updater.Download(cx, u, func(err error) {
		if err == nil {
			updater.InstallOnQuit(cx) // ou updater.Install(cx, nil) para reiniciar já
		}
	})
})
```

- `true` em `Find` verifica como as verificações automáticas, lançamentos graduais incluídos. Também encontra uma versão que o usuário pulou na janela do NSGo: não avise sobre `updater.Status(cx).Skipped`.
- As `Notes` de cada versão são Markdown no idioma que o app mostra, ou as padrão. Notas guardadas num arquivo ao lado do manifesto têm `Markdown` vazio até `updater.LoadNotes(cx, r.Notes, func(markdown string, err error) {…})` lê-las. Mostre-as com `ui.TextView{Markdown: markdown}`.
- `updater.Status(cx)` acompanha o download (`Phase`, `Loaded`, `Total`) até a atualização ficar pronta (`PhaseReady`).
- `Install` instala já e reinicia. `InstallOnQuit` instala quando o app fecha, no Linux, no Windows e no macOS; o instalador do Android pergunta ao usuário, então use `Install` lá.

### Configurar em tempo de execução

`updater.Configure`, antes de `nsgo.Run`, substitui o que `nsgo build` tira de `updates` no `nsgo.yaml`, para apps compilados de outro jeito, como com `go build` ou Nix, ou que decidem ao iniciar:

```go
updater.Configure(updater.Config{
	Version:  version, // como seu build define
	Feed:     "https://example.com/downloads/nsgo-update.yaml",
	Keys:     []string{"mldsa65-ed25519:…"}, // updates.key
	Feeds:    map[string]string{"nightly": "https://example.com/nightly/nsgo-update.yaml"},
	Channels: map[string][]string{"nightly": {"beta", ""}},
	Schedule: &updater.Schedule{Checks: true, Downloads: true},
})
nsgo.Run(app)
```

- Cada campo definido substitui o do `nsgo.yaml`; um vazio o mantém. Há também `Mirrors`, `Target` e `Policy`.
- Um build que o `nsgo build` não fez se atualiza sozinho assim que nomeia um feed; `nsgo dev` nunca verifica.
- `Feeds` dá a um canal seu próprio manifesto, e `Channels` diz quais canais um canal também pega. Um canal que ele não nomeia pega os seus e os do fluxo padrão.
- Linux, Windows, macOS e Android a leem.
