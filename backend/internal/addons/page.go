package addons

import (
	"io"
	"os"
)

const HTMLPage = "html"
const MaxPageSize = 1 << 20

func (c Catalog) Page(id string) ([]byte, error) {
	if !addonID.MatchString(id) || id == TelegramID {
		return nil, os.ErrNotExist
	}
	root, err := os.OpenRoot(c.Dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	filename := id + ".json"
	if err := requireRegular(root, filename, MaxManifestSize); err != nil {
		return nil, err
	}
	manifestFile, err := root.Open(filename)
	if err != nil {
		return nil, err
	}
	defer manifestFile.Close()
	var manifest Manifest
	if err := decodeManifest(manifestFile, &manifest); err != nil {
		return nil, err
	}
	if !manifest.valid(id) || manifest.UI != HTMLPage {
		return nil, os.ErrNotExist
	}

	filename = id + ".html"
	if err := requireRegular(root, filename, MaxPageSize); err != nil {
		return nil, err
	}
	page, err := root.Open(filename)
	if err != nil {
		return nil, err
	}
	defer page.Close()
	body, err := io.ReadAll(io.LimitReader(page, MaxPageSize+1))
	if len(body) > MaxPageSize {
		return nil, os.ErrNotExist
	}
	return body, err
}

func requireRegular(root *os.Root, name string, maxSize int64) error {
	info, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSize {
		return os.ErrNotExist
	}
	return nil
}
