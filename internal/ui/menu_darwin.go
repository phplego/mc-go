package ui

import "slices"

// init removes the Linux attribute editor and the ext2 recovery group.
// The remaining separator belongs to the following configuration commands.
func init() {
	file := slices.Index(menus[1], "Cha&ttr\tC-x e")
	menus[1] = slices.Delete(menus[1], file, file+1)
	recovery := slices.Index(menus[2], "&Undelete files (ext2fs only)")
	menus[2] = slices.Delete(menus[2], recovery, recovery+2)
}
