package harness

import (
	"errors"
	"io/fs"
	"os"

	"github.com/griffinclark/vbear/web"
)

// EditorFiles returns the harness editor built into this program. Developers
// can pass a directory with their own build of web/.
func EditorFiles(directory string) (fs.FS, error) {
	files := web.Files()
	if directory != "" {
		root, err := os.OpenRoot(directory)
		if err != nil {
			return nil, err
		}
		files = root.FS()
	}
	if info, err := fs.Stat(files, "index.html"); err != nil || !info.Mode().IsRegular() {
		if directory != "" {
			return nil, errors.New("this folder has no built editor; run npm run build in web/ and pass web/dist")
		}
		return nil, errors.New("this copy of vbear was built without the editor; build it with make build, or install a released version")
	}
	return files, nil
}
