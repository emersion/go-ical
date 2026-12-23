package ical

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestEncoder(t *testing.T) {
	var buf bytes.Buffer
	if err := NewEncoder(&buf).Encode(exampleCalendar); err != nil {
		t.Fatalf("Encode() = %v", err)
	}
	s := buf.String()

	if s != exampleCalendarStr {
		t.Errorf("Encode() = \n%v\nbut want:\n%v", s, exampleCalendarStr)
	}
}

func TestEncoderParamLineBreak(t *testing.T) {
	for _, v := range []string{"a\r\nATTACH:b", "a\rb", "a\nb"} {
		prop := Prop{Name: PropAttendee, Params: Params{ParamCommonName: {v}}, Value: "mailto:a@example.org"}
		if err := NewEncoder(&bytes.Buffer{}).encodeProp(&prop); err == nil {
			t.Errorf("encodeProp() with param value %q = nil, want an error", v)
		}
	}
}

func TestEncoderEventEndValueType(t *testing.T) {
	event := NewEvent()
	event.Props.SetText(PropUID, "uid@example.org")
	event.Props.SetDateTime(PropDateTimeStamp, time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC))
	event.Props.SetDate(PropDateTimeStart, time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC))
	event.Props.SetDateTime(PropDateTimeEnd, time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC))

	cal := NewCalendar()
	cal.Props.SetText(PropVersion, "2.0")
	cal.Props.SetText(PropProductID, "-//example//EN")
	cal.Children = append(cal.Children, event.Component)

	err := NewEncoder(&bytes.Buffer{}).Encode(cal)
	if err == nil {
		t.Fatal("Encode() with a DATE DTSTART and a DATE-TIME DTEND = nil, want an error")
	}
	for _, want := range []string{"DTSTART", "DTEND"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Encode() error = %v, want it to mention %v", err, want)
		}
	}
}
