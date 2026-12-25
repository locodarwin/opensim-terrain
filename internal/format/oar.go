package format

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// OAR is an OpenSim region archive.
const OAR = "oar"

var errOAR = errors.New("the archive is damaged, or isn't an OpenSim region archive")

// StripOAR copies only what matters to terrain out of a region archive. Most
// of an archive is pictures and objects, and there can be gigabytes of them.
func StripOAR(w io.Writer, r io.Reader) error {
	b := bufio.NewReaderSize(r, 1<<16)
	r = b
	if head, _ := b.Peek(2); len(head) == 2 && head[0] == 0x1f && head[1] == 0x8b {
		z, err := gzip.NewReader(b)
		if err != nil {
			return errOAR
		}
		r = z
	}
	in, out := tar.NewReader(r), tar.NewWriter(w)
	terrains := 0
	for {
		h, err := in.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return archiveError(err)
		}
		dir := path.Base(path.Dir(h.Name))
		isTerrain := dir == "terrains"
		if h.Typeflag != tar.TypeReg || !isTerrain && dir != "settings" && h.Name != "archive.xml" {
			continue
		}
		if isTerrain {
			terrains++
		}
		if h.Size > 256<<20 || !isTerrain && h.Size > 1<<20 || terrains > 256 {
			return errors.New("the archive holds more terrain than this app reads")
		}
		if err := out.WriteHeader(&tar.Header{Name: h.Name, Size: h.Size, Mode: 0o600}); err != nil {
			return errOAR
		}
		if _, err := io.Copy(out, in); err != nil {
			return archiveError(err)
		}
	}
	if terrains == 0 {
		return errors.New("there is no terrain in this archive")
	}
	// Whoever is sending the archive expects all of it to be read.
	if _, err := io.Copy(io.Discard, b); err != nil {
		return archiveError(err)
	}
	return out.Close()
}

// archiveError keeps errors about the connection, such as a limit on size.
func archiveError(err error) error {
	if errors.Is(err, tar.ErrHeader) || errors.Is(err, gzip.ErrChecksum) || errors.Is(err, gzip.ErrHeader) || errors.Is(err, io.ErrUnexpectedEOF) {
		return errOAR
	}
	return err
}

var (
	waterHeight = regexp.MustCompile(`<WaterHeight>\s*(-?[\d.]+)\s*</WaterHeight>`)
	regionSize  = regexp.MustCompile(`<size_in_meters>\s*(\d+)\s*,\s*(\d+)\s*</size_in_meters>`)
)

// decodeOAR reads the terrain of one region from a stripped archive.
func decodeOAR(f io.ReaderAt, size int64, how How) (*Grid, error) {
	type region struct {
		name string
		at   int
	}
	var regions []region
	var data []byte
	water := map[string]float64{} // by the folder of the region
	width := 0
	in := tar.NewReader(io.NewSectionReader(f, 0, size))
	for {
		h, err := in.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errOAR
		}
		if h.Size > 256<<20 {
			return nil, errOAR
		}
		dir := path.Dir(path.Dir(h.Name))
		switch {
		case path.Base(path.Dir(h.Name)) == "terrains":
			regions = append(regions, region{h.Name, len(regions)})
			if len(regions)-1 != how.Part {
				continue
			}
			if data, err = io.ReadAll(in); err != nil {
				return nil, errOAR
			}
		default:
			text, err := io.ReadAll(io.LimitReader(in, 1<<20))
			if err != nil {
				return nil, errOAR
			}
			if m := waterHeight.FindSubmatch(text); m != nil {
				water[dir], _ = strconv.ParseFloat(string(m[1]), 64)
			}
			if m := regionSize.FindSubmatch(text); m != nil {
				width, _ = strconv.Atoi(string(m[1]))
			}
		}
	}
	if data == nil {
		return nil, errors.New("there is no such region in the archive")
	}
	name := regions[how.Part].name
	g, err := Decode(name, data, "", 0)
	if errors.Is(err, ErrWidth) && width > 0 { // a region that isn't square
		g, err = Decode(name, data, "", width)
	}
	if err != nil {
		return nil, fmt.Errorf("the terrain in the archive can't be read: %w", err)
	}
	g.Kind, g.Kinds = OAR, nil
	g.Water = water[path.Dir(path.Dir(name))]
	for _, r := range regions {
		base := path.Base(r.name)
		g.Parts = append(g.Parts, strings.TrimSuffix(base, path.Ext(base)))
	}
	return g, nil
}
