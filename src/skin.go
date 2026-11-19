package main

// 原生皮肤系统：色值与 v2-skins.html 的皮肤令牌一一对应，默认暖纸浅。
// 换肤只换令牌不动布局；accentSoft / rowSel 由 accent 按设计稿透明度混色派生。

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type skin struct {
	name                                     string
	bg, panel, title, border                 uint32
	text, text2, text3                       uint32
	primary, ptext, accent                   uint32
	accentSoft, rowSel                       uint32
}

func blend(c, base uint32, alpha float64) uint32 {
	mix := func(sh uint) uint32 {
		a := float64((c >> sh) & 0xFF)
		b := float64((base >> sh) & 0xFF)
		return uint32(b + (a-b)*alpha + 0.5)
	}
	return mix(16)<<16 | mix(8)<<8 | mix(0)
}

func brighten(c uint32, f float64) uint32 {
	ch := func(sh uint) uint32 {
		v := float64((c>>sh)&0xFF) * f
		if v > 255 {
			v = 255
		}
		return uint32(v)
	}
	return ch(16)<<16 | ch(8)<<8 | ch(0)
}

var skins = []skin{
	{"墨黑白", 0x141518, 0x1C1E22, 0x191B1F, 0x2E3138, 0xECEDEF, 0x9BA0A8, 0x6B7078, 0xF5F6F8, 0x141518, 0xECEDEF,
		blend(0xECEDEF, 0x141518, .10), blend(0xECEDEF, 0x141518, .08)},
	{"翡翠绿", 0x0E1712, 0x141F18, 0x121A14, 0x26332B, 0xE8EFE9, 0x94A89C, 0x61746A, 0x10B981, 0x07130D, 0x34D399,
		blend(0x34D399, 0x0E1712, .15), blend(0x34D399, 0x0E1712, .12)},
	{"靛夜蓝", 0x10131C, 0x171B29, 0x141827, 0x2B3142, 0xEAEDF6, 0x98A0B6, 0x6C7288, 0x5E6AD2, 0xFFFFFF, 0x8089E8,
		blend(0x8089E8, 0x10131C, .15), blend(0x8089E8, 0x10131C, .12)},
	{"暖纸浅", 0xFAF8F3, 0xFFFFFF, 0xF1EDE4, 0xE4DFD3, 0x24211A, 0x6F685A, 0xA69D8C, 0xA9701C, 0xFFFDF8, 0xC98A2B,
		blend(0xC98A2B, 0xFAF8F3, .12), blend(0xC98A2B, 0xFAF8F3, .10)},
}

var gSkin = 3 // 默认暖纸浅
var gView = 5 // 默认详细信息视图

func skinCfgPath() string { return filepath.Join(dataDir(), "ui.json") }

type uiCfg struct {
	Skin int
	Lang string
	View int
}

func loadSkin() {
	b, err := os.ReadFile(skinCfgPath())
	if err != nil {
		return
	}
	var v uiCfg
	if json.Unmarshal(b, &v) == nil {
		if v.Skin >= 0 && v.Skin < len(skins) {
			gSkin = v.Skin
		}
		if v.View >= 0 && v.View < 8 {
			gView = v.View
		}
		loadLang(v.Lang)
	}
}

func saveUI() {
	b, _ := json.Marshal(uiCfg{Skin: gSkin, Lang: langCodes[gLang], View: gView})
	os.WriteFile(skinCfgPath(), b, 0644)
}

func saveSkin() { saveUI() }

// reloadSkinIfChanged：重读 ui.json，皮肤/语言变了才应用并返回 true（跨进程实时跟随）
func reloadSkinIfChanged() bool {
	b, err := os.ReadFile(skinCfgPath())
	if err != nil {
		return false
	}
	var v uiCfg
	if json.Unmarshal(b, &v) != nil {
		return false
	}
	changed := false
	if v.Skin >= 0 && v.Skin < len(skins) && v.Skin != gSkin {
		gSkin = v.Skin
		changed = true
	}
	if v.Lang != "" && v.Lang != langCodes[gLang] {
		loadLang(v.Lang)
		changed = true
	}
	return changed
}

func cur() skin { return skins[gSkin] }