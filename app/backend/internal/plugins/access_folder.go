package plugins

// FolderOf names the folder id was given that holds file (a real path, links
// followed) and the path inside it with forward slashes, as the plugin
// finds it under HOLYARRS_PLUGIN_FOLDER_<NAME>. ok is false when no folder
// of id holds it, or its approval does not cover what it asks for.
func (e *Engine) FolderOf(id, file string) (name, rel string, ok bool) {
	return e.folderOf(id, file, false)
}

// WritableFolderOf is FolderOf for a folder id may also write in.
func (e *Engine) WritableFolderOf(id, file string) (name, rel string, ok bool) {
	return e.folderOf(id, file, true)
}
