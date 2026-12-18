package importer

import (
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/Az0res/gpx-atlas/internal/geo"
	"github.com/Az0res/gpx-atlas/internal/gpxio"
	"github.com/muktihari/fit/decoder"
	"github.com/muktihari/fit/profile/filedef"
)

func ParseFIT(r io.Reader, fallbackName string) (*gpxio.Document, error) {
	dec := decoder.New(r)
	fitData, err := dec.Decode()
	if err != nil {
		return nil, fmt.Errorf("decode fit: %w", err)
	}

	act := filedef.NewActivity(fitData.Messages...)
	doc := &gpxio.Document{
		Name:         fallbackName,
		ActivityType: "other",
	}

	if len(act.Sessions) > 0 {
		sess := act.Sessions[0]
		sport := sess.Sport.String()
		subSport := sess.SubSport.String()
		combined := strings.TrimSpace(subSport + " " + sport)
		doc.ActivityType = gpxio.NormalizeActivityType(combined)
		if !sess.StartTime.IsZero() {
			t := sess.StartTime.UTC()
			doc.Time = &t
		}
	} else if len(act.Sports) > 0 {
		doc.ActivityType = gpxio.NormalizeActivityType(act.Sports[0].SubSport.String() + " " + act.Sports[0].Sport.String())
		if act.Sports[0].Name != "" && doc.Name == fallbackName {
			doc.Name = act.Sports[0].Name
		}
	}

	for _, rec := range act.Records {
		lat := rec.PositionLatDegrees()
		lon := rec.PositionLongDegrees()
		if math.IsNaN(lat) || math.IsNaN(lon) || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
			continue
		}
		if math.Abs(lat) < 0.0001 && math.Abs(lon) < 0.0001 {
			continue
		}
		p := geo.Point{
			Lat: lat,
			Lon: lon,
		}
		ele := rec.EnhancedAltitudeScaled()
		if math.IsNaN(ele) {
			ele = rec.AltitudeScaled()
		}
		if !math.IsNaN(ele) && ele > -500 && ele < 9000 {
			p.Ele = ele
			p.HasEle = true
		}
		if !rec.Timestamp.IsZero() {
			t := rec.Timestamp.UTC()
			p.Time = &t
			if doc.Time == nil {
				tCopy := t
				doc.Time = &tCopy
			}
		}
		doc.Points = append(doc.Points, p)
	}

	if len(doc.Points) == 0 {
		return nil, fmt.Errorf("fit file contains no GPS trackpoints")
	}
	return doc, nil
}
