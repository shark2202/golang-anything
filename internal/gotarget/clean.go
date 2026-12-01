package gotarget

import (
	"os"
	"path/filepath"
)

// Clean 删除端口和仓库下的 .golang-anything 临时目录；dry 只返回路径。
func Clean(root string, dry bool) ([]string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	var paths []string
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == WorkDir {
			paths = append(paths, path)
			if !dry {
				if err := os.RemoveAll(path); err != nil {
					return err
				}
			}
			return filepath.SkipDir
		}
		return nil
	})
	return paths, err
}
