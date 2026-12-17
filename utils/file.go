package utils

import (
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Exists reports whether the named file or directory exists.
func Exists(name string) bool {
	if _, err := os.Stat(name); err != nil {
		if os.IsNotExist(err) {
			return false
		}
	}
	return true
}

// IsDir determine whether the file is dir
func IsDir(path string) bool {
	s, err := os.Stat(path)
	if err != nil {
		return false
	}
	return s.IsDir()
}

// CreateDirPath creates a directory if it does not exist.
func CreateDirPath(dirPath string) error {
	return os.MkdirAll(dirPath, 0755)
}

func DeleteDir(path string) error {
	return os.RemoveAll(path)
}

// IsEmpty returns whether the given directory is empty.
func IsEmpty(name string) (bool, error) {
	f, err := os.Open(name)
	if err != nil {
		return false, err
	}
	defer f.Close()

	_, err = f.Readdirnames(1) // Or f.Readdir(1)
	if err == io.EOF {
		return true, nil
	}
	return false, err // Either not empty or error, suits both cases
}

func Join(elem ...string) string {
	res := path.Join(elem...)
	if res == "\\" {
		res = "/"
	}
	return res
}

func Split(p string) (string, string) {
	return path.Split(p)
}

func Ext(name string) string {
	return strings.TrimPrefix(path.Ext(name), ".")
}

// DirSize return the size of the directory (KB)
func DirSize(path string) (float64, error) {
	var size int64
	err := filepath.Walk(path, func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			size += info.Size()
		}
		return err
	})
	sizeKB := float64(size) / 1024.0

	return sizeKB, err
}

func RemoveIndex(s []os.DirEntry, index int) []os.DirEntry {
	return append(s[:index], s[index+1:]...)
}

func FilterValidSegmentDirs(segmentsDirs []os.DirEntry) []os.DirEntry {
	filtered := segmentsDirs[:0]
	for _, de := range segmentsDirs {
		if !de.IsDir() {
			continue
		}
		sParts := strings.Split(de.Name(), "_")
		if len(sParts) != 2 {
			continue
		}
		if _, err := strconv.ParseUint(sParts[1], 10, 64); err != nil {
			continue
		}
		filtered = append(filtered, de)
	}
	return filtered
}
func SortFileNameAscend(segmentsDirs []os.DirEntry) {

	sort.Slice(segmentsDirs, func(i, j int) bool {
		pathA := segmentsDirs[i].Name()
		pathB := segmentsDirs[j].Name()
		a, err1 := strconv.ParseUint(pathA[strings.LastIndex(pathA, "_")+1:], 10, 64)
		b, err2 := strconv.ParseUint(pathB[strings.LastIndex(pathB, "_")+1:], 10, 64)
		if err1 != nil || err2 != nil {
			return pathA < pathB
		}
		return a < b
	})
}

func GetBaseName(path string) string { return filepath.Base(path) }
