package classfile

import (
	"archive/zip"
	"encoding/json"
	"io"
	"log"
	"sort"
	"strings"
)

// Jar is an open server jar whose classes are parsed on first use.
type Jar struct {
	z        *zip.ReadCloser
	files    map[string]*zip.File
	classes  map[string]*Class
	Version  string // version.json: "26.4"
	Protocol int    // version.json: 778
}

// OpenJar opens a jar (the unbundled server-V.jar from tools/fetchjar.sh).
func OpenJar(path string) (*Jar, error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	j := &Jar{z: z, files: map[string]*zip.File{}, classes: map[string]*Class{}}
	for _, f := range z.File {
		j.files[f.Name] = f
		if f.Name == "version.json" {
			rc, err := f.Open()
			if err != nil {
				continue
			}
			var v struct {
				Name     string `json:"name"`
				Protocol int    `json:"protocol_version"`
			}
			json.NewDecoder(rc).Decode(&v)
			rc.Close()
			j.Version, j.Protocol = v.Name, v.Protocol
		}
	}
	return j, nil
}

// Close closes the jar.
func (j *Jar) Close() error { return j.z.Close() }

// Names lists the classes under prefix (internal names, "net/minecraft/"), sorted.
func (j *Jar) Names(prefix string) []string {
	var out []string
	for n := range j.files {
		if strings.HasPrefix(n, prefix) && strings.HasSuffix(n, ".class") {
			out = append(out, strings.TrimSuffix(n, ".class"))
		}
	}
	sort.Strings(out)
	return out
}

// Load returns a class by internal name, or nil when the jar does not have it.
func (j *Jar) Load(name string) *Class {
	if c, ok := j.classes[name]; ok {
		return c
	}
	var c *Class
	if f := j.files[name+".class"]; f != nil {
		rc, err := f.Open()
		if err == nil {
			b, _ := io.ReadAll(rc)
			rc.Close()
			c, err = Parse(b)
			if err != nil {
				log.Printf("%s: %v", name, err)
			}
		}
	}
	j.classes[name] = c
	return c
}
