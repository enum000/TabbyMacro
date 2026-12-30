package main

import "slices"

var pUILanguage = kernel32.NewProc("GetUserDefaultUILanguage")

// systemRussian — понятен ли русский тому, кто выбрал язык Windows: русский, украинский, белорусский или казахский.
func systemRussian() bool {
	id, _, _ := pUILanguage.Call()
	return slices.Contains([]uintptr{0x19, 0x22, 0x23, 0x3f}, id&0x3ff)
}
