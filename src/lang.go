package main

// 多语言：所有界面文本走 T()/Tf()。语言顺序固定，ui.json 持久化。
// 顺序：简中 繁中 英 日 韩 法 德 西 俄 葡 意

import (
	"fmt"
)

var langCodes = []string{"zh-CN", "zh-TW", "en", "ja", "ko", "fr", "de", "es", "ru", "pt", "it"}

var langNames = []string{"简体中文", "繁體中文", "English", "日本語", "한국어", "Français", "Deutsch", "Español", "Русский", "Português", "Italiano"}

var gLang = 0

func langIdx(code string) int {
	for i, c := range langCodes {
		if c == code {
			return i
		}
	}
	return 0
}

func T(key string) string {
	if v, ok := tr[key]; ok {
		return v[gLang]
	}
	return key
}

func Tf(key string, a ...any) string { return fmt.Sprintf(T(key), a...) }

func loadLang(code string) { gLang = langIdx(code) }

// appBrand：标题栏应用名随语言——中文界面叫「镜匣」，其余叫 Mirbox
func appBrand() string {
	if gLang == 0 || gLang == 1 {
		return "镜匣"
	}
	return "Mirbox"
}

var tr = map[string][11]string{
	"tagline": {
		"只读镜像挂载 · 双击压缩包打开，右键可挂载为盘符",
		"唯讀映像掛載 · 雙擊壓縮包開啟，右鍵可掛載為磁碟機",
		"Read-only mounting · double-click to browse, right-click to mount as drive",
		"読み取り専用マウント · ダブルクリックで閲覧、右クリックでドライブとしてマウント",
		"읽기 전용 마운트 · 더블클릭으로 열기, 우클릭으로 드라이브 마운트",
		"Montage lecture seule · double-clic pour parcourir, clic droit pour monter en lecteur",
		"Schreibgeschütztes Mounten · Doppelklick zum Durchsuchen, Rechtsklick zum Mounten als Laufwerk",
		"Montaje de solo lectura · doble clic para explorar, clic derecho para montar como unidad",
		"Монтирование только для чтения · двойной клик — просмотр, правый клик — подключить как диск",
		"Montagem somente leitura · clique duplo para navegar, clique direito para montar como unidade",
		"Mount in sola lettura · doppio clic per sfogliare, tasto destro per montare come unità",
	},
	"chipManager": {"挂载管理器", "掛載管理器", "Mount Manager", "マウントマネージャー", "마운트 관리자", "Gestionnaire de montages", "Mount-Manager", "Gestor de montajes", "Менеджер монтирований", "Gerenciador de montagens", "Gestore mount"},
	"chipMountsFmt": {
		"当前挂载 %d 个", "目前掛載 %d 個", "%d mounted", "%d 件マウント中", "%d개 마운트됨",
		"%d montés", "%d gemountet", "%d montados", "Смонтировано: %d", "%d montados", "%d montati",
	},
	"metaMount":      {"只读挂载 · 右键可卸载", "唯讀掛載 · 右鍵可卸載", "Read-only · right-click to unmount", "読み取り専用 · 右クリックで解除", "읽기 전용 · 우클릭으로 해제", "Lecture seule · clic droit pour démonter", "Schreibgeschützt · Rechtsklick zum Auswerfen", "Solo lectura · clic derecho para desmontar", "Только чтение · правый клик — отключить", "Somente leitura · clique direito para desmontar", "Sola lettura · tasto destro per smontare"},
	"btnMountFile":   {"挂载文件…", "掛載檔案…", "Mount file…", "ファイルをマウント…", "파일 마운트…", "Monter un fichier…", "Datei mounten…", "Montar archivo…", "Смонтировать файл…", "Montar arquivo…", "Monta file…"},
	"btnUnmount":     {"卸载", "卸載", "Unmount", "マウント解除", "마운트 해제", "Démonter", "Auswerfen", "Desmontar", "Отключить", "Desmontar", "Smonta"},
	"btnOpen":        {"打开", "開啟", "Open", "開く", "열기", "Ouvrir", "Öffnen", "Abrir", "Открыть", "Abrir", "Apri"},
	"btnRefresh":     {"刷新", "重新整理", "Refresh", "更新", "새로 고침", "Actualiser", "Aktualisieren", "Actualizar", "Обновить", "Atualizar", "Aggiorna"},
	"btnMountThis":   {"挂载这个包", "掛載這個包", "Mount this archive", "このアーカイブをマウント", "이 압축 파일 마운트", "Monter cette archive", "Dieses Archiv mounten", "Montar este archivo", "Смонтировать этот архив", "Montar este arquivo", "Monta questo archivio"},
	"btnOpenSel":     {"打开选中", "開啟選取項目", "Open selected", "選択項目を開く", "선택 항목 열기", "Ouvrir la sélection", "Auswahl öffnen", "Abrir seleccionado", "Открыть выбранное", "Abrir selecionado", "Apri selezionato"},
	"btnExtractAll":  {"解压全部", "解壓縮全部", "Extract all", "すべて展開", "모두 압축 해제", "Tout extraire", "Alle entpacken", "Extraer todo", "Распаковать всё", "Extrair tudo", "Estrai tutto"},
	"btnView":        {"查看", "檢視", "View", "表示", "보기", "Affichage", "Ansicht", "Ver", "Вид", "Exibir", "Visualizza"},
	"btnAssoc":       {"格式关联", "格式關聯", "File associations", "ファイル関連付け", "파일 연결", "Associations de fichiers", "Dateizuordnungen", "Asociaciones de archivos", "Ассоциации файлов", "Associações de arquivos", "Associazioni file"},
	"btnLang":        {"语言", "語言", "Language", "言語", "언어", "Langue", "Sprache", "Idioma", "Язык", "Idioma", "Lingua"},
	"btnUpdate":      {"检查更新", "檢查更新", "Check updates", "更新を確認", "업데이트 확인", "Vérifier les mises à jour", "Updates prüfen", "Buscar actualizaciones", "Проверить обновления", "Verificar atualizações", "Controlla aggiornamenti"},
	"hintDrop":       {"拖入压缩包即可挂载", "拖入壓縮包即可掛載", "Drop an archive to mount", "アーカイブをドロップでマウント", "압축 파일을 끌어다 놓으면 마운트", "Déposez une archive pour monter", "Archiv ablegen zum Mounten", "Suelta un archivo para montar", "Перетащите архив для монтирования", "Solte um arquivo para montar", "Trascina un archivio per montare"},
	"colFile":        {"文件", "檔案", "File", "ファイル", "파일", "Fichier", "Datei", "Archivo", "Файл", "Arquivo", "File"},
	"colDrive":       {"盘符", "磁碟機", "Drive", "ドライブ", "드라이브", "Lecteur", "Laufwerk", "Unidad", "Диск", "Unidade", "Unità"},
	"colEngine":      {"引擎", "引擎", "Engine", "エンジン", "엔진", "Moteur", "Engine", "Motor", "Движок", "Motor", "Motore"},
	"colPath":        {"完整路径", "完整路徑", "Full path", "フルパス", "전체 경로", "Chemin complet", "Vollständiger Pfad", "Ruta completa", "Полный путь", "Caminho completo", "Percorso completo"},
	"colName":        {"名称", "名稱", "Name", "名前", "이름", "Nom", "Name", "Nombre", "Имя", "Nome", "Nome"},
	"colType":        {"类型", "類型", "Type", "種類", "형식", "Type", "Typ", "Tipo", "Тип", "Tipo", "Tipo"},
	"colSize":        {"大小", "大小", "Size", "サイズ", "크기", "Taille", "Größe", "Tamaño", "Размер", "Tamanho", "Dimensione"},
	"emptyMounts":    {"还没有挂载 · 拖入压缩包即可挂载", "還沒有掛載 · 拖入壓縮包即可掛載", "Nothing mounted · drop an archive to mount", "マウントなし · アーカイブをドロップでマウント", "마운트 없음 · 압축 파일을 끌어다 놓으세요", "Aucun montage · déposez une archive", "Nichts gemountet · Archiv ablegen", "Nada montado · suelta un archivo", "Ничего не смонтировано · перетащите архив", "Nada montado · solte um arquivo", "Nessun mount · trascina un archivio"},
	"emptyArchive":   {"压缩包是空的", "壓縮包是空的", "The archive is empty", "アーカイブは空です", "압축 파일이 비어 있습니다", "L'archive est vide", "Das Archiv ist leer", "El archivo está vacío", "Архив пуст", "O arquivo está vazio", "L'archivio è vuoto"},
	"statusReadyFmt": {"就绪 · 共 %d 个条目", "就緒 · 共 %d 個項目", "Ready · %d items", "準備完了 · %d 項目", "준비 · %d개 항목", "Prêt · %d éléments", "Bereit · %d Einträge", "Listo · %d elementos", "Готово · элементов: %d", "Pronto · %d itens", "Pronto · %d elementi"},
	"statusSelFmt":   {" · 选中 %s", " · 選取 %s", " · selected %s", " · 選択: %s", " · 선택: %s", " · sélection : %s", " · ausgewählt: %s", " · seleccionado: %s", " · выбрано: %s", " · selecionado: %s", " · selezionato: %s"},
	"statusMountsFmt": {
		"当前挂载 %d 个 · 拖入压缩包即可挂载", "目前掛載 %d 個 · 拖入壓縮包即可掛載",
		"%d mounted · drop an archive to mount", "%d 件マウント中 · ドロップでマウント", "%d개 마운트됨 · 끌어다 놓으면 마운트",
		"%d montés · déposez une archive", "%d gemountet · Archiv ablegen", "%d montados · suelta un archivo",
		"Смонтировано: %d · перетащите архив", "%d montados · solte um arquivo", "%d montati · trascina un archivio",
	},
	"loadingFmt":     {"正在读取 %s…", "正在讀取 %s…", "Reading %s…", "%s を読み込み中…", "%s 읽는 중…", "Lecture de %s…", "Lese %s…", "Leyendo %s…", "Чтение %s…", "Lendo %s…", "Lettura di %s…"},
	"extractOneFmt":  {"正在提取 %s…", "正在擷取 %s…", "Extracting %s…", "%s を展開中…", "%s 추출 중…", "Extraction de %s…", "Entpacke %s…", "Extrayendo %s…", "Извлечение %s…", "Extraindo %s…", "Estrazione di %s…"},
	"unmountOkFmt":   {"已卸载 %s", "已卸載 %s", "Unmounted %s", "%s を解除しました", "%s 마운트 해제됨", "Démonté : %s", "%s ausgeworfen", "Desmontado %s", "Отключено: %s", "Desmontado %s", "Smontato %s"},
	"unmountFailFmt": {"卸载失败: %s", "卸載失敗: %s", "Unmount failed: %s", "解除失敗: %s", "마운트 해제 실패: %s", "Échec du démontage : %s", "Auswerfen fehlgeschlagen: %s", "Error al desmontar: %s", "Ошибка отключения: %s", "Falha ao desmontar: %s", "Smontaggio non riuscito: %s"},
	"refreshedFmt":   {"已刷新（%d 个挂载）", "已重新整理（%d 個掛載）", "Refreshed (%d mounted)", "更新しました（%d 件）", "새로 고침(%d개)", "Actualisé (%d montés)", "Aktualisiert (%d gemountet)", "Actualizado (%d montados)", "Обновлено (%d)", "Atualizado (%d montados)", "Aggiornato (%d mount)"},
	"mountingFmt":    {"正在挂载 %s…", "正在掛載 %s…", "Mounting %s…", "%s をマウント中…", "%s 마운트 중…", "Montage de %s…", "Mounte %s…", "Montando %s…", "Монтирование %s…", "Montando %s…", "Montaggio di %s…"},
	"extractingFmt":  {"正在解压 %s…", "正在解壓縮 %s…", "Extracting %s…", "%s を展開中…", "%s 압축 해제 중…", "Extraction de %s…", "Entpacke %s…", "Extrayendo %s…", "Распаковка %s…", "Extraindo %s…", "Estrazione di %s…"},
	"mountOkFmt": {
		"挂载成功：%s → %s（卷标 = 压缩包名）", "掛載成功：%s → %s（磁碟區標籤 = 壓縮包名）",
		"Mounted: %s → %s (label = archive name)", "マウント成功：%s → %s（ラベル = アーカイブ名）", "마운트 성공: %s → %s (레이블 = 압축 파일명)",
		"Monté : %s → %s (étiquette = nom de l'archive)", "Gemountet: %s → %s (Label = Archivname)",
		"Montado: %s → %s (etiqueta = nombre del archivo)", "Смонтировано: %s → %s (метка = имя архива)",
		"Montado: %s → %s (rótulo = nome do arquivo)", "Montato: %s → %s (etichetta = nome archivio)",
	},
	"mountFailFmt":      {"挂载失败: %s", "掛載失敗: %s", "Mount failed: %s", "マウント失敗: %s", "마운트 실패: %s", "Échec du montage : %s", "Mounten fehlgeschlagen: %s", "Error al montar: %s", "Ошибка монтирования: %s", "Falha ao montar: %s", "Mount non riuscito: %s"},
	"extractOk":         {"解压完成 → 同名文件夹（已自动打开）", "解壓縮完成 → 同名資料夾（已自動開啟）", "Extracted → folder with same name (opened)", "展開完了 → 同名フォルダー（自動で開きました）", "압축 해제 완료 → 같은 이름 폴더(자동 열림)", "Extrait → dossier du même nom (ouvert)", "Entpackt → gleichnamiger Ordner (geöffnet)", "Extraído → carpeta con el mismo nombre (abierta)", "Распаковано → одноимённая папка (открыта)", "Extraído → pasta de mesmo nome (aberta)", "Estratto → cartella con lo stesso nome (aperta)"},
	"extractFailFmt":    {"解压失败: %s", "解壓縮失敗: %s", "Extract failed: %s", "展開失敗: %s", "압축 해제 실패: %s", "Échec de l'extraction : %s", "Entpacken fehlgeschlagen: %s", "Error al extraer: %s", "Ошибка распаковки: %s", "Falha ao extrair: %s", "Estrazione non riuscita: %s"},
	"loadedFmt":         {"已加载 %d 个条目", "已載入 %d 個項目", "Loaded %d items", "%d 項目を読み込みました", "%d개 항목 로드됨", "%d éléments chargés", "%d Einträge geladen", "%d elementos cargados", "Загружено элементов: %d", "%d itens carregados", "%d elementi caricati"},
	"openFailFmt":       {"打开失败: %s", "開啟失敗: %s", "Open failed: %s", "開けませんでした: %s", "열기 실패: %s", "Échec de l'ouverture : %s", "Öffnen fehlgeschlagen: %s", "Error al abrir: %s", "Не удалось открыть: %s", "Falha ao abrir: %s", "Apertura non riuscita: %s"},
	"openedFmt":         {"已打开 %s", "已開啟 %s", "Opened %s", "%s を開きました", "%s 열림", "Ouvert : %s", "Geöffnet: %s", "Abierto: %s", "Открыто: %s", "Aberto: %s", "Aperto: %s"},
	"browseOpenFailFmt": {"打不开: %s", "無法開啟: %s", "Cannot open: %s", "開けません: %s", "열 수 없음: %s", "Impossible d'ouvrir : %s", "Kann nicht öffnen: %s", "No se puede abrir: %s", "Не открывается: %s", "Não é possível abrir: %s", "Impossibile aprire: %s"},
	"unreadable":        {"无法读取", "無法讀取", "Unreadable", "読み取れません", "읽을 수 없음", "Illisible", "Nicht lesbar", "Ilegible", "Нечитаемо", "Ilegível", "Illeggibile"},
	"entriesFmt":        {"%d 个条目", "%d 個項目", "%d items", "%d 項目", "%d개 항목", "%d éléments", "%d Einträge", "%d elementos", "Элементов: %d", "%d itens", "%d elementi"},
	"dirTag":            {"<目录>", "<目錄>", "<DIR>", "<DIR>", "<DIR>", "<DIR>", "<ORDNER>", "<CARPETA>", "<ПАПКА>", "<PASTA>", "<CARTELLA>"},
	"viewXL":            {"超大图标", "超大圖示", "Extra large icons", "特大アイコン", "아주 큰 아이콘", "Très grandes icônes", "Sehr große Symbole", "Iconos muy grandes", "Огромные значки", "Ícones extra grandes", "Icone molto grandi"},
	"viewL":             {"大图标", "大圖示", "Large icons", "大アイコン", "큰 아이콘", "Grandes icônes", "Große Symbole", "Iconos grandes", "Крупные значки", "Ícones grandes", "Icone grandi"},
	"viewM":             {"中图标", "中圖示", "Medium icons", "中アイコン", "중간 아이콘", "Icônes moyennes", "Mittelgroße Symbole", "Iconos medianos", "Средние значки", "Ícones médios", "Icone medie"},
	"viewS":             {"小图标", "小圖示", "Small icons", "小アイコン", "작은 아이콘", "Petites icônes", "Kleine Symbole", "Iconos pequeños", "Мелкие значки", "Ícones pequenos", "Icone piccole"},
	"viewList":          {"列表", "清單", "List", "一覧", "목록", "Liste", "Liste", "Lista", "Список", "Lista", "Elenco"},
	"viewDetails":       {"详细信息", "詳細資料", "Details", "詳細", "자세히", "Détails", "Details", "Detalles", "Таблица", "Detalhes", "Dettagli"},
	"viewTiles":         {"平铺", "並排", "Tiles", "タイル", "바둑판", "Mosaïques", "Kacheln", "Mosaicos", "Плитка", "Lado a lado", "Affiancate"},
	"viewContent":       {"内容", "內容", "Content", "コンテンツ", "내용", "Contenu", "Inhalt", "Contenido", "Содержимое", "Conteúdo", "Contenuto"},
	"upHint":            {"Backspace 返回上级", "Backspace 返回上層", "Backspace = up one level", "Backspace で上の階層へ", "Backspace = 상위 폴더", "Retour arrière = niveau supérieur", "Rücktaste = eine Ebene höher", "Retroceso = subir un nivel", "Backspace — на уровень вверх", "Backspace = subir um nível", "Backspace = livello superiore"},
	"assocTitle":        {"格式关联", "格式關聯", "File associations", "ファイル関連付け", "파일 연결", "Associations de fichiers", "Dateizuordnungen", "Asociaciones de archivos", "Ассоциации файлов", "Associações de arquivos", "Associazioni file"},
	"assocColExt":       {"格式", "格式", "Format", "形式", "형식", "Format", "Format", "Formato", "Формат", "Formato", "Formato"},
	"assocColCur":       {"当前默认程序", "目前預設程式", "Current default", "現在の既定アプリ", "현재 기본 프로그램", "Programme par défaut", "Aktuelles Standardprogramm", "Programa predeterminado", "Текущая программа", "Programa padrão", "Programma predefinito"},
	"assocColState":     {"状态", "狀態", "Status", "状態", "상태", "État", "Status", "Estado", "Статус", "Status", "Stato"},
	"assocYes":          {"已关联", "已關聯", "Associated", "関連付け済み", "연결됨", "Associé", "Zugeordnet", "Asociado", "Назначено", "Associado", "Associato"},
	"assocNo":           {"未关联", "未關聯", "Not associated", "未関連付け", "연결 안 됨", "Non associé", "Nicht zugeordnet", "Sin asociar", "Не назначено", "Não associado", "Non associato"},
	"assocAll":          {"全部关联", "全部關聯", "Associate all", "すべて関連付け", "모두 연결", "Tout associer", "Alle zuordnen", "Asociar todo", "Назначить все", "Associar tudo", "Associa tutto"},
	"assocNone":         {"全部取消", "全部取消", "Unassociate all", "すべて解除", "모두 해제", "Tout dissocier", "Alle lösen", "Desasociar todo", "Снять все", "Desassociar tudo", "Rimuovi tutto"},
	"assocApply":        {"应用", "套用", "Apply", "適用", "적용", "Appliquer", "Übernehmen", "Aplicar", "Применить", "Aplicar", "Applica"},
	"assocClose":        {"关闭", "關閉", "Close", "閉じる", "닫기", "Fermer", "Schließen", "Cerrar", "Закрыть", "Fechar", "Chiudi"},
	"assocHint":         {"仅当前用户，无需管理员权限", "僅目前使用者，無需管理員權限", "Current user only, no admin needed", "現在のユーザーのみ・管理者権限不要", "현재 사용자만, 관리자 권한 불필요", "Utilisateur actuel uniquement, sans admin", "Nur aktueller Benutzer, kein Admin nötig", "Solo usuario actual, sin administrador", "Только текущий пользователь, без админа", "Somente usuário atual, sem administrador", "Solo utente corrente, senza admin"},
	"assocBusy":         {"正在读取/写入关联，请稍候…", "正在讀取/寫入關聯，請稍候…", "Reading/writing associations, please wait…", "関連付けを読み書き中です…", "연결 정보를 읽는/쓰는 중…", "Lecture/écriture des associations…", "Zuordnungen werden gelesen/geschrieben…", "Leyendo/escribiendo asociaciones…", "Чтение/запись ассоциаций…", "Lendo/gravando associações…", "Lettura/scrittura associazioni…"},
	"assocSysDefault":   {"系统默认", "系統預設", "System default", "システム既定", "시스템 기본", "Défaut système", "Systemstandard", "Predeterminado del sistema", "Системный по умолчанию", "Padrão do sistema", "Predefinito di sistema"},
	"dlgTitle":          {"添加到压缩包", "加入到壓縮包", "Add to archive", "アーカイブに追加", "압축 파일에 추가", "Ajouter à l'archive", "Zum Archiv hinzufügen", "Añadir al archivo", "Добавить в архив", "Adicionar ao arquivo", "Aggiungi all'archivio"},
	"dlgOutName":        {"压缩包名", "壓縮包名稱", "Archive name", "アーカイブ名", "압축 파일 이름", "Nom de l'archive", "Archivname", "Nombre del archivo", "Имя архива", "Nome do arquivo", "Nome archivio"},
	"dlgBrowse":         {"浏览…", "瀏覽…", "Browse…", "参照…", "찾아보기…", "Parcourir…", "Durchsuchen…", "Examinar…", "Обзор…", "Procurar…", "Sfoglia…"},
	"dlgFmt":            {"格式", "格式", "Format", "形式", "형식", "Format", "Format", "Formato", "Формат", "Formato", "Formato"},
	"dlgLevel":          {"压缩等级", "壓縮等級", "Compression level", "圧縮レベル", "압축 수준", "Niveau de compression", "Kompressionsstufe", "Nivel de compresión", "Уровень сжатия", "Nível de compressão", "Livello di compressione"},
	"dlgDict":           {"字典大小", "字典大小", "Dictionary size", "辞書サイズ", "사전 크기", "Taille du dictionnaire", "Wörterbuchgröße", "Tamaño de diccionario", "Размер словаря", "Tamanho do dicionário", "Dimensione dizionario"},
	"dlgThreads":        {"线程数", "執行緒數", "Threads", "スレッド数", "스레드 수", "Threads", "Threads", "Hilos", "Потоки", "Threads", "Thread"},
	"dlgSplit":          {"分卷压缩", "分卷壓縮", "Split volumes", "分割ボリューム", "분할 압축", "Volumes découpés", "Volumen aufteilen", "Volúmenes divididos", "Тома по частям", "Volumes divididos", "Volumi divisi"},
	"dlgPass":           {"密码（留空不加密）", "密碼（留空不加密）", "Password (empty = no encryption)", "パスワード（空欄 = 暗号化なし）", "암호(비우면 암호화 안 함)", "Mot de passe (vide = sans chiffrement)", "Passwort (leer = unverschlüsselt)", "Contraseña (vacío = sin cifrar)", "Пароль (пусто = без шифрования)", "Senha (vazio = sem criptografia)", "Password (vuoto = senza cifratura)"},
	"dlgOpenAfter":      {"完成后打开文件夹", "完成後開啟資料夾", "Open folder when done", "完了後にフォルダーを開く", "완료 후 폴더 열기", "Ouvrir le dossier à la fin", "Ordner nach Fertigstellung öffnen", "Abrir carpeta al terminar", "Открыть папку по завершении", "Abrir pasta ao concluir", "Apri cartella al termine"},
	"dlgKind":           {"压缩文件类型", "壓縮檔案類型", "Content type", "ファイル種別", "파일 유형", "Type de contenu", "Inhaltstyp", "Tipo de contenido", "Тип содержимого", "Tipo de conteúdo", "Tipo di contenuto"},
	"kindAuto":          {"通用（自动判断）", "通用（自動判斷）", "General (auto)", "汎用（自動判定）", "일반(자동 판단)", "Général (auto)", "Allgemein (auto)", "General (auto)", "Общий (авто)", "Geral (auto)", "Generale (auto)"},
	"kindText":          {"文字 / 代码", "文字 / 程式碼", "Text / code", "テキスト / コード", "텍스트 / 코드", "Texte / code", "Text / Code", "Texto / código", "Текст / код", "Texto / código", "Testo / codice"},
	"kindMedia":         {"图片 / 视频 / 已压缩", "圖片 / 影片 / 已壓縮", "Media / archives", "画像 / 動画 / 圧縮済み", "이미지 / 동영상 / 이미 압축됨", "Médias / archives", "Medien / Archive", "Medios / archivos", "Медиа / архивы", "Mídia / arquivos", "Media / archivi"},
	"kindHintAuto":      {"自动识别：能压则压，压不动快速打包", "自動識別：能壓則壓，壓不動快速打包", "Auto: compress if it helps, else fast pack", "自動判定：圧縮できるなら圧縮、できないなら高速パック", "자동 감지: 압축 가능하면 압축, 아니면 빠른 패킹", "Auto : compresse si utile, sinon emballage rapide", "Auto: komprimieren wenn sinnvoll, sonst schnell packen", "Auto: comprime si ayuda, si no empaqueta rápido", "Авто: сжимать если помогает, иначе быстрая упаковка", "Auto: comprime se ajudar, senão empacota rápido", "Auto: comprime se utile, altrimenti impacchetta rapido"},
	"kindHintText":      {"重复多，通常可省 60–80%", "重複多，通常可省 60–80%", "Repetitive: usually 60–80% smaller", "繰り返しが多い：通常 60–80% 削減", "반복이 많음: 보통 60–80% 절약", "Répétitif : souvent 60–80 % de gain", "Viele Wiederholungen: meist 60–80 % Ersparnis", "Repetitivo: suele ahorrar 60–80 %", "Много повторов: обычно 60–80 % экономии", "Repetitivo: costuma poupar 60–80 %", "Ripetitivo: di solito 60–80 % in meno"},
	"kindHintMedia":     {"已压缩过，≈100% 不变，快速打包", "已壓縮過，≈100% 不變，快速打包", "Already compressed: ~100%, fast pack", "圧縮済み：≈100% 変わらず、高速パック", "이미 압축됨: ≈100% 그대로, 빠른 패킹", "Déjà compressé : ≈100 %, emballage rapide", "Bereits komprimiert: ≈100 %, schnell packen", "Ya comprimido: ≈100 %, empaquetado rápido", "Уже сжато: ≈100 %, быстрая упаковка", "Já comprimido: ≈100 %, empacotamento rápido", "Già compresso: ≈100 %, impacchettamento rapido"},
	"dlgHint": {
		"加密支持 mb / 7z / zip；分卷存为 .001 连号，Mirbox 与 7-Zip 可打开首卷",
		"加密支援 mb / 7z / zip；分卷存為 .001 連號，Mirbox 與 7-Zip 可開啟首卷",
		"Encryption: mb / 7z / zip; volumes saved as .001 series, open the first with Mirbox or 7-Zip",
		"暗号化は mb / 7z / zip 対応。分割は .001 連番で保存、先頭を Mirbox / 7-Zip で開けます",
		"암호화: mb / 7z / zip 지원. 분할은 .001 연번 저장, 첫 볼륨을 Mirbox/7-Zip로 열기",
		"Chiffrement : mb / 7z / zip ; volumes en .001, ouvrez le premier avec Mirbox ou 7-Zip",
		"Verschlüsselung: mb / 7z / zip; Teile als .001-Reihe, ersten Teil mit Mirbox/7-Zip öffnen",
		"Cifrado: mb / 7z / zip; volúmenes .001, abre el primero con Mirbox o 7-Zip",
		"Шифрование: mb / 7z / zip; тома .001, первый открывается Mirbox / 7-Zip",
		"Criptografia: mb / 7z / zip; volumes .001, abra o primeiro com Mirbox/7-Zip",
		"Cifratura: mb / 7z / zip; volumi .001, apri il primo con Mirbox/7-Zip",
	},
	"dlgCancel":     {"取消", "取消", "Cancel", "キャンセル", "취소", "Annuler", "Abbrechen", "Cancelar", "Отмена", "Cancelar", "Annulla"},
	"dlgOk":         {"确定", "確定", "OK", "OK", "확인", "OK", "OK", "Aceptar", "ОК", "OK", "OK"},
	"dlgClose":      {"关闭", "關閉", "Close", "閉じる", "닫기", "Fermer", "Schließen", "Cerrar", "Закрыть", "Fechar", "Chiudi"},
	"dlgOpenFolder": {"打开文件夹", "開啟資料夾", "Open folder", "フォルダーを開く", "폴더 열기", "Ouvrir le dossier", "Ordner öffnen", "Abrir carpeta", "Открыть папку", "Abrir pasta", "Apri cartella"},
	"dlgDoneFmt": {
		"压缩完成 → %s（%s）", "壓縮完成 → %s（%s）", "Done → %s (%s)", "圧縮完了 → %s（%s）", "압축 완료 → %s (%s)",
		"Terminé → %s (%s)", "Fertig → %s (%s)", "Completado → %s (%s)", "Готово → %s (%s)", "Concluído → %s (%s)", "Completato → %s (%s)",
	},
	"dlgNeedName":      {"请填压缩包名", "請填壓縮包名稱", "Enter an archive name", "アーカイブ名を入力してください", "압축 파일 이름을 입력하세요", "Saisissez un nom d'archive", "Archivnamen eingeben", "Escribe un nombre de archivo", "Введите имя архива", "Informe o nome do arquivo", "Inserisci un nome archivio"},
	"fmtMb":            {".mb（Mirbox 专属，默认）", ".mb（Mirbox 專屬，預設）", ".mb (Mirbox native, default)", ".mb（Mirbox 専用・既定）", ".mb (Mirbox 전용, 기본)", ".mb (natif Mirbox, défaut)", ".mb (Mirbox nativ, Standard)", ".mb (nativo Mirbox, predeterminado)", ".mb (родной Mirbox, по умолч.)", ".mb (nativo Mirbox, padrão)", ".mb (nativo Mirbox, predefinito)"},
	"fmt7z":            {"7z（兼容）", "7z（相容）", "7z (compatible)", "7z（互換）", "7z (호환)", "7z (compatible)", "7z (kompatibel)", "7z (compatible)", "7z (совместимый)", "7z (compatível)", "7z (compatibile)"},
	"fmtZip":           {"zip（最通用）", "zip（最通用）", "zip (most universal)", "zip（最も汎用）", "zip (가장 범용)", "zip (universel)", "zip (universell)", "zip (universal)", "zip (универсальный)", "zip (universal)", "zip (universale)"},
	"fmtTar":           {"tar（仅打包）", "tar（僅打包）", "tar (store only)", "tar（格納のみ）", "tar (저장만)", "tar (sans compression)", "tar (nur packen)", "tar (solo empaquetar)", "tar (без сжатия)", "tar (sem compressão)", "tar (solo archivia)"},
	"fmtWim":           {"wim（Windows 映像）", "wim（Windows 映像）", "wim (Windows image)", "wim（Windows イメージ）", "wim (Windows 이미지)", "wim (image Windows)", "wim (Windows-Abbild)", "wim (imagen de Windows)", "wim (образ Windows)", "wim (imagem do Windows)", "wim (immagine Windows)"},
	"fmtIso":           {"iso（光盘映像）", "iso（光碟映像）", "iso (disc image)", "iso（ディスクイメージ）", "iso (디스크 이미지)", "iso (image disque)", "iso (Disc-Image)", "iso (imagen de disco)", "iso (образ диска)", "iso (imagem de disco)", "iso (immagine disco)"},
	"lvlFast":          {"最快（LZMA2，日常）", "最快（LZMA2，日常）", "Fastest (LZMA2, daily)", "最速（LZMA2・日常）", "가장 빠름(LZMA2, 일상)", "Rapide (LZMA2, quotidien)", "Schnell (LZMA2, Alltag)", "Rápido (LZMA2, diario)", "Быстрый (LZMA2, обычный)", "Rápido (LZMA2, diário)", "Veloce (LZMA2, quotidiano)"},
	"lvlStd":           {"标准（LZMA2，推荐）", "標準（LZMA2，推薦）", "Normal (LZMA2, recommended)", "標準（LZMA2・推奨）", "표준(LZMA2, 권장)", "Normal (LZMA2, recommandé)", "Standard (LZMA2, empfohlen)", "Normal (LZMA2, recomendado)", "Обычный (LZMA2, рекомендуется)", "Normal (LZMA2, recomendado)", "Normale (LZMA2, consigliato)"},
	"lvlMax":           {"极限（ZPAQ，最省空间但慢）", "極限（ZPAQ，最省空間但慢）", "Extreme (ZPAQ, smallest but slow)", "極限（ZPAQ・最小だが遅い）", "극한(ZPAQ, 최소 용량이지만 느림)", "Extrême (ZPAQ, minimal mais lent)", "Extrem (ZPAQ, kleinste aber langsam)", "Extremo (ZPAQ, mínimo pero lento)", "Экстремальный (ZPAQ, минимум но медленно)", "Extremo (ZPAQ, menor mas lento)", "Estremo (ZPAQ, minimo ma lento)"},
	"dlgMultiN":        {"%d 个项目", "%d 個項目", "%d items", "%d 項目", "%d개 항목", "%d éléments", "%d Elemente", "%d elementos", "%d объектов", "%d itens", "%d elementi"},
	"progTitle":        {"正在压缩", "正在壓縮", "Compressing", "圧縮中", "압축 중", "Compression en cours", "Komprimierung läuft", "Comprimiendo", "Сжатие", "Comprimindo", "Compressione in corso"},
	"progDoneTitle":    {"压缩完成", "壓縮完成", "Compression complete", "圧縮完了", "압축 완료", "Compression terminée", "Komprimierung abgeschlossen", "Compresión completada", "Сжатие завершено", "Compressão concluída", "Compressione completata"},
	"progFailTitle":    {"压缩失败", "壓縮失敗", "Compression failed", "圧縮失敗", "압축 실패", "Échec de la compression", "Komprimierung fehlgeschlagen", "Error de compresión", "Ошибка сжатия", "Falha na compressão", "Compressione non riuscita"},
	"progCancel":       {"取消", "取消", "Cancel", "キャンセル", "취소", "Annuler", "Abbrechen", "Cancelar", "Отмена", "Cancelar", "Annulla"},
	"progClose":        {"关闭", "關閉", "Close", "閉じる", "닫기", "Fermer", "Schließen", "Cerrar", "Закрыть", "Fechar", "Chiudi"},
	"progOpen":         {"打开文件夹", "開啟資料夾", "Open folder", "フォルダーを開く", "폴더 열기", "Ouvrir le dossier", "Ordner öffnen", "Abrir carpeta", "Открыть папку", "Abrir pasta", "Apri cartella"},
	"progCancelling":   {"正在取消…", "正在取消…", "Cancelling…", "キャンセル中…", "취소 중…", "Annulation…", "Wird abgebrochen…", "Cancelando…", "Отмена…", "Cancelando…", "Annullamento…"},
	"progRunFmt":       {"%d%% · 已用 %s · 原始 %s", "%d%% · 已用 %s · 原始 %s", "%d%% · elapsed %s · source %s", "%d%% · 経過 %s · 元 %s", "%d%% · 경과 %s · 원본 %s", "%d%% · écoulé %s · source %s", "%d%% · Dauer %s · Quelle %s", "%d%% · transcurrido %s · origen %s", "%d%% · прошло %s · исходник %s", "%d%% · decorrido %s · origem %s", "%d%% · trascorso %s · origine %s"},
	"progRunIndet":     {"已用 %s · 原始 %s（极限档）", "已用 %s · 原始 %s（極限檔）", "elapsed %s · source %s (extreme)", "経過 %s · 元 %s（極限）", "경과 %s · 원본 %s(극한)", "écoulé %s · source %s (extrême)", "Dauer %s · Quelle %s (extrem)", "transcurrido %s · origen %s (extremo)", "прошло %s · исходник %s (экстрим)", "decorrido %s · origem %s (extremo)", "trascorso %s · origine %s (estremo)"},
	"extTitle":         {"正在解压", "正在解壓", "Extracting", "展開中", "압축 해제 중", "Extraction en cours", "Entpacken läuft", "Extrayendo", "Извлечение", "Extraindo", "Estrazione in corso"},
	"extDoneTitle":     {"解压完成", "解壓完成", "Extraction complete", "展開完了", "압축 해제 완료", "Extraction terminée", "Entpacken abgeschlossen", "Extracción completada", "Извлечение завершено", "Extração concluída", "Estrazione completata"},
	"extFailTitle":     {"解压失败", "解壓失敗", "Extraction failed", "展開失敗", "압축 해제 실패", "Échec de l'extraction", "Entpacken fehlgeschlagen", "Error de extracción", "Ошибка извлечения", "Falha na extração", "Estrazione non riuscita"},
	"extDoneFmt":       {"共 %s · 用时 %s", "共 %s · 用時 %s", "%s total · took %s", "計 %s · 所要 %s", "총 %s · 소요 %s", "%s au total · durée %s", "%s gesamt · Dauer %s", "%s en total · tardó %s", "всего %s · заняло %s", "%s no total · levou %s", "%s totali · tempo %s"},
	"extRunIndet":      {"已用 %s · 共 %s", "已用 %s · 共 %s", "elapsed %s · %s total", "経過 %s · 計 %s", "경과 %s · 총 %s", "écoulé %s · %s au total", "Dauer %s · %s gesamt", "transcurrido %s · %s en total", "прошло %s · всего %s", "decorrido %s · %s no total", "trascorso %s · %s totali"},
	"extRunMulti":      {"第 %d/%d 个 · 已用 %s", "第 %d/%d 個 · 已用 %s", "item %d/%d · elapsed %s", "%d/%d 件目 · 経過 %s", "%d/%d 번째 · 경과 %s", "élément %d/%d · écoulé %s", "Element %d/%d · Dauer %s", "elemento %d/%d · transcurrido %s", "элемент %d/%d · прошло %s", "item %d/%d · decorrido %s", "elemento %d/%d · trascorso %s"},
	"progDoneFmt":      {"原始 %s → 结果 %s（%.1f%%）", "原始 %s → 結果 %s（%.1f%%）", "Source %s → result %s (%.1f%%)", "元 %s → 結果 %s（%.1f%%）", "원본 %s → 결과 %s(%.1f%%)", "Source %s → résultat %s (%.1f%%)", "Quelle %s → Ergebnis %s (%.1f%%)", "Origen %s → resultado %s (%.1f%%)", "Исходник %s → результат %s (%.1f%%)", "Origem %s → resultado %s (%.1f%%)", "Origine %s → risultato %s (%.1f%%)"},
	"thrAuto":          {"自动", "自動", "Auto", "自動", "자동", "Auto", "Auto", "Auto", "Авто", "Auto", "Auto"},
	"splitNone":        {"不分卷", "不分卷", "No split", "分割なし", "분할 안 함", "Sans découpage", "Nicht aufteilen", "Sin dividir", "Без разбиения", "Sem divisão", "Senza divisione"},
	"splitCD":          {"700 MB（CD）", "700 MB（CD）", "700 MB (CD)", "700 MB（CD）", "700 MB (CD)", "700 Mo (CD)", "700 MB (CD)", "700 MB (CD)", "700 МБ (CD)", "700 MB (CD)", "700 MB (CD)"},
	"splitDVD":         {"4.7 GB（DVD）", "4.7 GB（DVD）", "4.7 GB (DVD)", "4.7 GB（DVD）", "4.7 GB (DVD)", "4,7 Go (DVD)", "4,7 GB (DVD)", "4,7 GB (DVD)", "4,7 ГБ (DVD)", "4,7 GB (DVD)", "4,7 GB (DVD)"},
	"splitUSB":         {"8 GB（U盘）", "8 GB（USB）", "8 GB (USB stick)", "8 GB（USB）", "8 GB (USB)", "8 Go (clé USB)", "8 GB (USB-Stick)", "8 GB (USB)", "8 ГБ (флешка)", "8 GB (pendrive)", "8 GB (chiavetta)"},
	"typeDir":          {"文件夹", "資料夾", "Folder", "フォルダー", "폴더", "Dossier", "Ordner", "Carpeta", "Папка", "Pasta", "Cartella"},
	"typeExe":          {"可执行文件", "可執行檔", "Executable", "実行ファイル", "실행 파일", "Exécutable", "Ausführbare Datei", "Ejecutable", "Исполняемый файл", "Executável", "Eseguibile"},
	"typePs1":          {"PowerShell 脚本", "PowerShell 腳本", "PowerShell script", "PowerShell スクリプト", "PowerShell 스크립트", "Script PowerShell", "PowerShell-Skript", "Script de PowerShell", "Скрипт PowerShell", "Script PowerShell", "Script PowerShell"},
	"typeBat":          {"批处理脚本", "批次腳本", "Batch script", "バッチスクリプト", "배치 스크립트", "Script batch", "Batchskript", "Script por lotes", "Пакетный скрипт", "Script em lote", "Script batch"},
	"typeMd":           {"Markdown 文档", "Markdown 文件", "Markdown document", "Markdown ドキュメント", "Markdown 문서", "Document Markdown", "Markdown-Dokument", "Documento Markdown", "Документ Markdown", "Documento Markdown", "Documento Markdown"},
	"typeTxt":          {"文本文件", "文字檔", "Text file", "テキストファイル", "텍스트 파일", "Fichier texte", "Textdatei", "Archivo de texto", "Текстовый файл", "Arquivo de texto", "File di testo"},
	"typeIco":          {"图标文件", "圖示檔", "Icon file", "アイコンファイル", "아이콘 파일", "Fichier icône", "Symboldatei", "Archivo de icono", "Файл значка", "Arquivo de ícone", "File icona"},
	"typeImg":          {"图片", "圖片", "Image", "画像", "이미지", "Image", "Bild", "Imagen", "Изображение", "Imagem", "Immagine"},
	"typeArc":          {"压缩包", "壓縮包", "Archive", "アーカイブ", "압축 파일", "Archive", "Archiv", "Archivo comprimido", "Архив", "Arquivo compactado", "Archivio"},
	"typeGo":           {"Go 源码", "Go 原始碼", "Go source", "Go ソース", "Go 소스", "Source Go", "Go-Quellcode", "Código Go", "Исходник Go", "Código Go", "Sorgente Go"},
	"typePy":           {"Python 脚本", "Python 腳本", "Python script", "Python スクリプト", "Python 스크립트", "Script Python", "Python-Skript", "Script de Python", "Скрипт Python", "Script Python", "Script Python"},
	"typeCfg":          {"配置文件", "設定檔", "Config file", "設定ファイル", "구성 파일", "Fichier de configuration", "Konfigurationsdatei", "Archivo de configuración", "Файл конфигурации", "Arquivo de configuração", "File di configurazione"},
	"typeWeb":          {"网页文件", "網頁檔", "Web file", "Web ファイル", "웹 파일", "Fichier web", "Webdatei", "Archivo web", "Веб-файл", "Arquivo web", "File web"},
	"typePdf":          {"PDF 文档", "PDF 文件", "PDF document", "PDF ドキュメント", "PDF 문서", "Document PDF", "PDF-Dokument", "Documento PDF", "Документ PDF", "Documento PDF", "Documento PDF"},
	"typeWord":         {"Word 文档", "Word 文件", "Word document", "Word ドキュメント", "Word 문서", "Document Word", "Word-Dokument", "Documento Word", "Документ Word", "Documento Word", "Documento Word"},
	"typeExcel":        {"Excel 表格", "Excel 試算表", "Excel spreadsheet", "Excel スプレッドシート", "Excel 스프레드시트", "Feuille Excel", "Excel-Tabelle", "Hoja de Excel", "Таблица Excel", "Planilha Excel", "Foglio Excel"},
	"typeAudio":        {"音频", "音訊", "Audio", "オーディオ", "오디오", "Audio", "Audio", "Audio", "Аудио", "Áudio", "Audio"},
	"typeVideo":        {"视频", "視訊", "Video", "ビデオ", "비디오", "Vidéo", "Video", "Vídeo", "Видео", "Vídeo", "Video"},
	"typeFileFmt":      {"%s 文件", "%s 檔", "%s file", "%s ファイル", "%s 파일", "Fichier %s", "%s-Datei", "Archivo %s", "Файл %s", "Arquivo %s", "File %s"},
	"typeFile":         {"文件", "檔案", "File", "ファイル", "파일", "Fichier", "Datei", "Archivo", "Файл", "Arquivo", "File"},
	"winFail":          {"窗口创建失败", "視窗建立失敗", "Window creation failed", "ウィンドウ作成に失敗", "창 생성 실패", "Échec de création de la fenêtre", "Fenstererstellung fehlgeschlagen", "Error al crear la ventana", "Не удалось создать окно", "Falha ao criar a janela", "Creazione finestra non riuscita"},
	"dlgStop":          {"停止", "停止", "Stop", "停止", "중지", "Arrêter", "Stopp", "Parar", "Стоп", "Parar", "Ferma"},
	"dlgCompressing":   {"压缩中…", "壓縮中…", "Compressing…", "圧縮中…", "압축 중…", "Compression…", "Komprimiere…", "Comprimiendo…", "Сжатие…", "Comprimindo…", "Compressione…"},
	"dlgRetry":         {"重试", "重試", "Try again", "再試行", "다시 시도", "Réessayer", "Erneut", "Reintentar", "Повторить", "Tentar novamente", "Riprova"},
	"dlgCancelled":     {"已取消压缩", "已取消壓縮", "Compression cancelled", "圧縮をキャンセルしました", "압축 취소됨", "Compression annulée", "Komprimierung abgebrochen", "Compresión cancelada", "Сжатие отменено", "Compressão cancelada", "Compressione annullata"},
	"dlgFailFmt":       {"压缩失败: %s", "壓縮失敗: %s", "Compression failed: %s", "圧縮失敗: %s", "압축 실패: %s", "Échec de la compression : %s", "Komprimierung fehlgeschlagen: %s", "Error de compresión: %s", "Ошибка сжатия: %s", "Falha na compressão: %s", "Compressione non riuscita: %s"},
	"dlgInternalFmt":   {"内部错误: %v", "內部錯誤: %v", "Internal error: %v", "内部エラー: %v", "내부 오류: %v", "Erreur interne : %v", "Interner Fehler: %v", "Error interno: %v", "Внутренняя ошибка: %v", "Erro interno: %v", "Errore interno: %v"},
	"dlgWorkingSecFmt": {"正在压缩… %ds", "正在壓縮… %ds", "Compressing… %ds", "圧縮中… %d秒", "압축 중… %d초", "Compression… %ds", "Komprimiere… %ds", "Comprimiendo… %ds", "Сжатие… %dс", "Comprimindo… %ds", "Compressione… %ds"},
	"dlgWorkingFmt":    {"正在压缩… %d%% · %s / %s · %ds", "正在壓縮… %d%% · %s / %s · %ds", "Compressing… %d%% · %s / %s · %ds", "圧縮中… %d%% · %s / %s · %d秒", "압축 중… %d%% · %s / %s · %d초", "Compression… %d%% · %s / %s · %ds", "Komprimiere… %d%% · %s / %s · %ds", "Comprimiendo… %d%% · %s / %s · %ds", "Сжатие… %d%% · %s / %s · %dс", "Comprimindo… %d%% · %s / %s · %ds", "Compressione… %d%% · %s / %s · %ds"},
	"dlgPassCue":       {"留空 = 不加密", "留空 = 不加密", "Empty = no encryption", "空欄 = 暗号化なし", "비우면 암호화 안 함", "Vide = sans chiffrement", "Leer = unverschlüsselt", "Vacío = sin cifrar", "Пусто = без шифрования", "Vazio = sem criptografia", "Vuoto = senza cifratura"},
	"dlgPickFolder":    {"选择压缩包保存位置", "選擇壓縮包儲存位置", "Choose where to save the archive", "アーカイブの保存先を選択", "압축 파일 저장 위치 선택", "Choisir l'emplacement de l'archive", "Speicherort des Archivs wählen", "Elegir dónde guardar el archivo", "Выберите папку для архива", "Escolher onde salvar o arquivo", "Scegli dove salvare l'archivio"},
	"dlgSrcBadge":      {"源", "源", "Src", "元", "원본", "Src", "Quelle", "Origen", "Источник", "Origem", "Origine"},
	"pickMountTitle":   {"选择要挂载的压缩包", "選擇要掛載的壓縮包", "Select an archive to mount", "マウントするアーカイブを選択", "마운트할 압축 파일 선택", "Sélectionner une archive à monter", "Zu mountendes Archiv wählen", "Seleccionar archivo para montar", "Выберите архив для монтирования", "Selecionar arquivo para montar", "Seleziona archivio da montare"},
	"pickFilterArc":    {"压缩包", "壓縮包", "Archives", "アーカイブ", "압축 파일", "Archives", "Archive", "Archivos", "Архивы", "Arquivos", "Archivi"},
	"pickFilterAll":    {"所有文件", "所有檔案", "All files", "すべてのファイル", "모든 파일", "Tous les fichiers", "Alle Dateien", "Todos los archivos", "Все файлы", "Todos os arquivos", "Tutti i file"},
	"errNoSuchEntry":   {"条目不存在", "項目不存在", "Entry not found", "項目が見つかりません", "항목을 찾을 수 없음", "Entrée introuvable", "Eintrag nicht gefunden", "Entrada no encontrada", "Запись не найдена", "Entrada não encontrada", "Voce non trovata"},
	"engZip":           {"自研引擎", "自研引擎", "Native engine", "自前エンジン", "자체 엔진", "Moteur natif", "Native Engine", "Motor nativo", "Свой движок", "Motor nativo", "Motore nativo"},
	"engTarGz":         {"TAR.GZ 引擎", "TAR.GZ 引擎", "TAR.GZ engine", "TAR.GZ エンジン", "TAR.GZ 엔진", "Moteur TAR.GZ", "TAR.GZ-Engine", "Motor TAR.GZ", "Движок TAR.GZ", "Motor TAR.GZ", "Motore TAR.GZ"},
	"engTar":           {"TAR 引擎", "TAR 引擎", "TAR engine", "TAR エンジン", "TAR 엔진", "Moteur TAR", "TAR-Engine", "Motor TAR", "Движок TAR", "Motor TAR", "Motore TAR"},
	"engGzip":          {"GZIP 引擎", "GZIP 引擎", "GZIP engine", "GZIP エンジン", "GZIP 엔진", "Moteur GZIP", "GZIP-Engine", "Motor GZIP", "Движок GZIP", "Motor GZIP", "Motore GZIP"},
	"engBzip2":         {"BZIP2 引擎", "BZIP2 引擎", "BZIP2 engine", "BZIP2 エンジン", "BZIP2 엔진", "Moteur BZIP2", "BZIP2-Engine", "Motor BZIP2", "Движок BZIP2", "Motor BZIP2", "Motore BZIP2"},
	"eng7z":            {"7z 引擎", "7z 引擎", "7z engine", "7z エンジン", "7z 엔진", "Moteur 7z", "7z-Engine", "Motor 7z", "Движок 7z", "Motor 7z", "Motore 7z"},
	"engDescStream":    {"流式读取 · 不落盘", "串流讀取 · 不落盤", "Streaming · no temp files", "ストリーム読込 · 展開なし", "스트리밍 · 임시 파일 없음", "Lecture en flux · sans fichier temp", "Streaming · keine Temp-Dateien", "Lectura en flujo · sin temporales", "Потоково · без временных файлов", "Leitura em fluxo · sem temporários", "Streaming · senza file temporanei"},
	"engDescIndex":     {"解压索引 · 只落索引", "解壓索引 · 只落索引", "Index only · minimal temp", "索引のみ展開 · 最小限", "인덱스만 · 최소 임시", "Index seul · temp minimal", "Nur Index · minimal", "Solo índice · mínimo", "Только индекс · минимум", "Só índice · mínimo", "Solo indice · minimo"},
	"engDescCache":     {"打开时解到缓存", "開啟時解到快取", "Extract to cache on open", "開時にキャッシュへ展開", "열 때 캐시에 추출", "Extraction en cache à l'ouverture", "Beim Öffnen in Cache", "Extraer a caché al abrir", "В кэш при открытии", "Extrair para cache ao abrir", "In cache all'apertura"},
	"engDescCached":    {"已解到缓存 · 卸载清理", "已解到快取 · 卸載清理", "Cached · cleaned on unmount", "キャッシュ済み · 解除時に削除", "캐시됨 · 해제 시 정리", "En cache · nettoyé au démontage", "Im Cache · beim Auswerfen geleert", "En caché · se limpia al desmontar", "В кэше · очистка при отключении", "Em cache · limpo ao desmontar", "In cache · pulito allo smontaggio"},
	"engDescOnDemand":  {"按需提取 · 打开才落盘", "按需擷取 · 開啟才落盤", "Extract on demand", "必要時に展開 · 開時のみ", "필요 시 추출 · 열 때만", "Extraction à la demande", "Bei Bedarf entpacken", "Extraer bajo demanda", "Извлечение по требованию", "Extrair sob demanda", "Estrazione su richiesta"},
}
