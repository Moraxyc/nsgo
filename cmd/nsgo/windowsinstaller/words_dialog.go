package windowsinstaller

import "fmt"

// Dialog buttons are bundled too: an explicit /LANG choice must not leave Cancel and Close in the operating system's unrelated display language.
type dialogWords struct {
	words
	Cancel, Close string
	// Denied names a folder and why the account may not write to it; Elevate gets the folder from an administrator.
	Denied, Elevate string
}

// deniedTranslations are Denied and Elevate in the languages words.go translates, by primary language.
var deniedTranslations = map[uint16][2]string{
	0x04: {"您的账户无法写入 %s：%s\n\n请以管理员身份为您的账户准备此文件夹，或选择其他文件夹。", "以管理员身份继续"},
	0x07: {"Ihr Konto darf nicht in %s schreiben: %s\n\nRichten Sie den Ordner als Administrator für Ihr Konto ein oder wählen Sie einen anderen.", "Als Administrator fortfahren"},
	0x0a: {"Su cuenta no puede escribir en %s: %s\n\nPrepare la carpeta para su cuenta como administrador o elija otra.", "Continuar como administrador"},
	0x0c: {"Votre compte ne peut pas écrire dans %s : %s\n\nPréparez ce dossier pour votre compte en tant qu’administrateur ou choisissez-en un autre.", "Continuer en tant qu’administrateur"},
	0x10: {"Il tuo account non può scrivere in %s: %s\n\nPrepara la cartella per il tuo account come amministratore o scegline un’altra.", "Continua come amministratore"},
	0x11: {"お使いのアカウントは %s に書き込めません: %s\n\n管理者としてこのフォルダーをアカウント用に準備するか、別のフォルダーを選択してください。", "管理者として続行"},
	0x12: {"사용자 계정으로 %s에 쓸 수 없습니다: %s\n\n관리자 권한으로 이 폴더를 준비하거나 다른 폴더를 선택하세요.", "관리자 권한으로 계속"},
	0x16: {"A sua conta não pode escrever em %s: %s\n\nPrepare a pasta para a sua conta como administrador ou escolha outra.", "Continuar como administrador"},
	0x19: {"Ваша учётная запись не может записывать в %s: %s\n\nПодготовьте папку от имени администратора или выберите другую.", "Продолжить от имени администратора"},
}

// deniedWords are Denied and Elevate in the installer's language where words.go translates it, else in English.
func deniedWords(text words, language uint16) [2]string {
	if text != english {
		if language == 0x0404 || language == 0x0c04 || language == 0x1404 {
			return [2]string{"您的帳戶無法寫入 %s：%s\n\n請以系統管理員身分為您的帳戶準備此資料夾，或選擇其他資料夾。", "以系統管理員身分繼續"}
		}
		if denied, ok := deniedTranslations[language&0x3ff]; ok {
			return denied
		}
	}
	return [2]string{"Your account may not write to %s: %s\n\nSet the folder up for your account as administrator, or choose another folder.", "Continue as administrator"}
}

var buttonTranslations = map[uint16][2]string{
	0x01: {"إلغاء", "إغلاق"}, 0x02: {"Отказ", "Затваряне"}, 0x03: {"Cancel·la", "Tanca"}, 0x04: {"取消", "关闭"},
	0x05: {"Zrušit", "Zavřít"}, 0x06: {"Annuller", "Luk"}, 0x07: {"Abbrechen", "Schließen"}, 0x08: {"Ακύρωση", "Κλείσιμο"},
	0x0a: {"Cancelar", "Cerrar"}, 0x0b: {"Peruuta", "Sulje"}, 0x0c: {"Annuler", "Fermer"}, 0x0d: {"ביטול", "סגירה"},
	0x0e: {"Mégse", "Bezárás"}, 0x10: {"Annulla", "Chiudi"}, 0x11: {"キャンセル", "閉じる"}, 0x12: {"취소", "닫기"},
	0x13: {"Annuleren", "Sluiten"}, 0x14: {"Avbryt", "Lukk"}, 0x15: {"Anuluj", "Zamknij"}, 0x16: {"Cancelar", "Fechar"},
	0x18: {"Anulează", "Închide"}, 0x19: {"Отмена", "Закрыть"}, 0x1a: {"Odustani", "Zatvori"}, 0x1b: {"Zrušiť", "Zavrieť"},
	0x1d: {"Avbryt", "Stäng"}, 0x1e: {"ยกเลิก", "ปิด"}, 0x1f: {"İptal", "Kapat"}, 0x21: {"Batal", "Tutup"},
	0x22: {"Скасувати", "Закрити"}, 0x24: {"Prekliči", "Zapri"}, 0x27: {"Atšaukti", "Užverti"}, 0x29: {"لغو", "بستن"}, 0x2a: {"Hủy", "Đóng"},
	0x281a: {"Откажи", "Затвори"}, 0x0c1a: {"Откажи", "Затвори"}, 0x241a: {"Otkaži", "Zatvori"}, 0x081a: {"Otkaži", "Zatvori"},
	0x0404: {"取消", "關閉"}, 0x0c04: {"取消", "關閉"}, 0x1404: {"取消", "關閉"},
}

func installerWords(m Manifest, language uint16) dialogWords {
	text := catalogWords(m, language)
	buttons := [2]string{"Cancel", "Close"}
	if text != english {
		var ok bool
		buttons, ok = buttonTranslations[language]
		if !ok {
			buttons, ok = buttonTranslations[language&0x3ff]
		}
		if !ok {
			buttons = [2]string{"Cancel", "Close"}
		}
	}
	denied := deniedWords(text, language)
	return dialogWords{text, buttons[0], buttons[1], denied[0], denied[1]}
}
func displayName(m Manifest, language uint16) string {
	for _, name := range m.Names {
		if name.Language == language {
			return name.Text
		}
	}
	for _, name := range m.Names {
		if name.Language&0x3ff == language&0x3ff {
			return name.Text
		}
	}
	return m.Name
}

// openWithTranslations label the folder verb (Manifest.FolderVerbKey) in the languages words.go translates, by primary language.
var openWithTranslations = map[uint16]string{
	0x04: "用 %s 打开", 0x07: "Mit %s öffnen", 0x0a: "Abrir con %s", 0x0c: "Ouvrir avec %s", 0x10: "Apri con %s",
	0x11: "%s で開く", 0x12: "%s(으)로 열기", 0x16: "Abrir com %s", 0x19: "Открыть с помощью %s",
}

// openWithLabel is the folder verb's label, "Open with" the app's name, in the installer's language where words.go translates it and the app has a name in it, else in English.
func openWithLabel(m Manifest, language uint16) string {
	format := "Open with %s"
	if catalogWords(m, language) != english {
		if language == 0x0404 || language == 0x0c04 || language == 0x1404 {
			format = "以 %s 開啟"
		} else if f, ok := openWithTranslations[language&0x3ff]; ok {
			format = f
		}
	}
	return fmt.Sprintf(format, displayName(m, language))
}
