package importer

import (
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Az0res/gpx-atlas/internal/geo"
	"github.com/Az0res/gpx-atlas/internal/gpxio"
)

type xmlTCX struct {
	Activities []xmlTCXActivity `xml:"Activities>Activity"`
}

type xmlTCXActivity struct {
	Sport string       `xml:"Sport,attr"`
	ID    string       `xml:"Id"`
	Notes string       `xml:"Notes"`
	Laps  []xmlTCXLap  `xml:"Lap"`
}

type xmlTCXLap struct {
	Trackpoints []xmlTCXTrackpoint `xml:"Track>Trackpoint"`
}

type xmlTCXTrackpoint struct {
	Time     string         `xml:"Time"`
	Position *xmlTCXPos     `xml:"Position"`
	Altitude *float64       `xml:"AltitudeMeters"`
}

type xmlTCXPos struct {
	Lat float64 `xml:"LatitudeDegrees"`
	Lon float64 `xml:"LongitudeDegrees"`
}

func ParseTCX(r io.Reader, fallbackName string) (*gpxio.Document, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var tcx xmlTCX
	if err := xml.Unmarshal(raw, &tcx); err != nil {
		return nil, fmt.Errorf("xml parse tcx: %w", err)
	}
	if len(tcx.Activities) == 0 {
		return nil, fmt.Errorf("tcx contains no activities")
	}

	act := tcx.Activities[0]
	doc := &gpxio.Document{
		Name:         strings.TrimSpace(act.Notes),
		ActivityType: gpxio.NormalizeActivityType(act.Sport),
	}
	if doc.Name == "" {
		doc.Name = fallbackName
	}

	for _, lap := range act.Laps {
		for _, tp := range lap.Trackpoints {
			if tp.Position == nil {
				continue
			}
			if tp.Position.Lat == 0 && tp.Position.Lon == 0 {
				continue
			}
			p := geo.Point{
				Lat: tp.Position.Lat,
				Lon: tp.Position.Lon,
			}
			if tp.Altitude != nil {
				p.Ele = *tp.Altitude
				p.HasEle = true
			}
			if tp.Time != "" {
				if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(tp.Time)); err == nil {
					u := t.UTC()
					p.Time = &u
					if doc.Time == nil {
						tCopy := u
						doc.Time = &tCopy
					}
				}
			}
			doc.Points = append(doc.Points, p)
		}
	}

	if doc.Time == nil && act.ID != "" {
		if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(act.ID)); err == nil {
			u := t.UTC()
			doc.Time = &u
		}
	}

	return doc, nil
}
