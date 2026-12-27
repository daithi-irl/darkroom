package media

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
)

// Meta holds the embedded details the tool uses. Dates are as recorded.
type Meta struct {
	Original   string // shutter time, local
	Digitized  string // scan or save time
	VideoLocal string // Apple's creation date, local with a UTC offset
	VideoUTC   string // generic video creation date
	HasGPS     bool
	Lat, Lon   float64
	Camera     string
	Pixels     string // such as 4032 x 3024
	ContentID  string // shared by the two halves of a Live Photo
}

const (
	batchSize = 200
	workers   = 4
)

// ReadMeta runs ExifTool over the files, several batches at a time. Files it
// cannot read are simply missing from the result.
func ReadMeta(paths []string) (map[string]Meta, error) {
	out := map[string]Meta{}
	if len(paths) == 0 {
		return out, nil
	}
	if _, err := exec.LookPath("exiftool"); err != nil {
		return nil, errors.New("ExifTool is not installed; run: brew install exiftool")
	}
	for _, p := range paths {
		// Each path is one line of ExifTool's input, so a line break in a
		// name could add options, and some of those run commands.
		if strings.ContainsAny(p, "\r\n") {
			return nil, fmt.Errorf("%q has a line break in its name; rename it first", p)
		}
	}
	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		errs []error
		slot = make(chan struct{}, workers)
	)
	for start := 0; start < len(paths); start += batchSize {
		batch := paths[start:min(start+batchSize, len(paths))]
		wg.Add(1)
		slot <- struct{}{}
		go func() {
			defer func() { <-slot; wg.Done() }()
			got, err := readBatch(batch)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
			}
			for k, v := range got {
				out[k] = v
			}
		}()
	}
	wg.Wait()
	return out, errors.Join(errs...)
}

func readBatch(paths []string) (map[string]Meta, error) {
	args := []string{"-j", "-n", "-G0", "-charset", "filename=utf8",
		"-DateTimeOriginal", "-DateCreated", "-CreateDate", "-CreationDate",
		"-ContentIdentifier", "-MediaGroupUUID",
		"-Composite:GPSLatitude", "-Composite:GPSLongitude", "-Make", "-Model", "-Composite:ImageSize"}
	// -config "" ignores personal settings that could change the output.
	cmd := exec.Command("exiftool", "-config", "", "-@", "-")
	cmd.Stdin = strings.NewReader(strings.Join(append(args, paths...), "\n") + "\n")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	data, runErr := cmd.Output()
	// One unreadable file gives a failing exit code but good output for the
	// rest, so only missing output counts as an error.
	var rows []map[string]any
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("ExifTool failed: %v: %s", errors.Join(runErr, err), strings.TrimSpace(stderr.String()))
	}
	out := map[string]Meta{}
	for _, r := range rows {
		get := func(keys ...string) string {
			for _, k := range keys {
				if v, ok := r[k]; ok {
					if s := strings.TrimSpace(fmt.Sprint(v)); s != "" {
						return s
					}
				}
			}
			return ""
		}
		m := Meta{
			Original:   get("EXIF:DateTimeOriginal", "XMP:DateTimeOriginal", "XMP:DateCreated", "MakerNotes:DateTimeOriginal", "RIFF:DateTimeOriginal", "H264:DateTimeOriginal"),
			Digitized:  get("EXIF:CreateDate", "XMP:CreateDate"),
			VideoLocal: get("QuickTime:CreationDate"),
			VideoUTC:   get("QuickTime:CreateDate"),
			Camera:     strings.TrimSpace(get("EXIF:Make", "QuickTime:Make") + " " + get("EXIF:Model", "QuickTime:Model")),
			Pixels:     strings.Replace(get("Composite:ImageSize"), " ", " x ", 1),
			ContentID:  get("MakerNotes:ContentIdentifier", "MakerNotes:MediaGroupUUID", "QuickTime:ContentIdentifier"),
		}
		lat, ok1 := r["Composite:GPSLatitude"].(float64)
		lon, ok2 := r["Composite:GPSLongitude"].(float64)
		if ok1 && ok2 && (lat != 0 || lon != 0) { // 0,0 means "no fix"
			m.HasGPS, m.Lat, m.Lon = true, lat, lon
		}
		out[get("SourceFile")] = m
	}
	return out, nil
}
