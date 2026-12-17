package proto

// Module "files" : explorateur de fichiers distant (requêtes synchrones).
const (
	ModuleFiles     = "files"
	FilesList       = "list"
	FilesStat       = "stat"
	FilesMkdir      = "mkdir"
	FilesRename     = "rename"
	FilesDelete     = "delete"
	FilesRead       = "read"  // lecture d'un bloc
	FilesWrite      = "write" // écriture d'un bloc (reprise par offset)
	FilesRoots      = "roots"
	FilesChunkBytes = 512 * 1024
)

type FilesRequest struct {
	Path      string `json:"path"`
	NewPath   string `json:"new_path,omitempty"`
	Offset    int64  `json:"offset,omitempty"`
	Length    int    `json:"length,omitempty"`
	Data      []byte `json:"data,omitempty"`
	Truncate  bool   `json:"truncate,omitempty"`
	Recursive bool   `json:"recursive,omitempty"`
}

type FileEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	Mode    string `json:"mode"`
	ModTime int64  `json:"mod_time"`
}

type FilesListResult struct {
	Path    string      `json:"path"`
	Entries []FileEntry `json:"entries"`
}

type FilesReadResult struct {
	Data []byte `json:"data"`
	EOF  bool   `json:"eof"`
	Size int64  `json:"size"`
}

// Terminal : flux "shell".
const StreamShell = "shell"

type ShellParams struct {
	Shell string `json:"shell,omitempty"` // vide = shell par défaut de l'OS
	Cols  int    `json:"cols"`
	Rows  int    `json:"rows"`
}
