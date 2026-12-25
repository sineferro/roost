// SPDX-License-Identifier: BSD-3-Clause

package admitted

import (
	"path/filepath"
	"strconv"
	"testing"

	"github.com/sineferro/roost/platform/answerer"
	"github.com/sineferro/roost/testing/fixtures"
	"github.com/sineferro/roost/testing/machines"
	"github.com/sineferro/roost/testing/testkit"
)

// Dumped writes recs as the capture directory of a crawl that fetched them, and returns its path.
func Dumped(t *testing.T, recs []answerer.Record) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "capture")
	testkit.Must(t, fixtures.Crawl(out, recs, machines.Crawled, "", ""))
	return out
}

// RootBody is the one resource RootDump holds: the service root, with a float the bytes must keep.
const RootBody = "{\"@odata.id\":\"/redfish/v1\",\n \"Id\":\"RootService\",\"N\":1.0}"

// RootDump writes a capture directory holding the service root alone, and returns its path.
func RootDump(t *testing.T) string {
	t.Helper()
	return Dumped(t, []answerer.Record{{Path: "/redfish/v1", Status: 200, Headers: []answerer.Header{
		{Name: "OData-Version", Value: "4.0"}, {Name: "content-type", Value: "application/json"},
		{Name: "Content-Length", Value: strconv.Itoa(len(RootBody))}}, Body: []byte(RootBody)}})
}

// The resources of the artificial unit LevelsDump writes, which the test roost's levels family keys.
const (
	LevelsSystem  = "/redfish/v1/Systems/Self"
	LevelsChassis = "/redfish/v1/Chassis/Self"
	LevelsImage   = "/redfish/v1/UpdateService/FirmwareInventory/Active"
)

// LevelsDump writes a capture directory of the artificial unit whose active image is named image, and returns its path. The
// test roost's levels family reads its key from it and tells its answers by the marks they carry.
func LevelsDump(t *testing.T, image string) string {
	t.Helper()
	body := func(path, text string) answerer.Record {
		return answerer.Record{Path: path, Status: 200, Body: []byte(text), Headers: []answerer.Header{
			{Name: "ETag", Value: `"0123456789abcdef"`}, {Name: "Content-Type", Value: "application/json; charset=UTF-8"},
			{Name: "Content-Length", Value: strconv.Itoa(len(text))}}}
	}
	return Dumped(t, []answerer.Record{
		body("/redfish/v1", `{"@odata.id":"/redfish/v1"}`),
		body(LevelsSystem, `{"@odata.id":"`+LevelsSystem+`","Model":"SYN-MODEL"}`),
		body("/redfish/v1/Chassis", `{"@odata.id":"/redfish/v1/Chassis","@odata.type":"#ChassisCollection.ChassisCollection",`+
			`"Members":[{"@odata.id":"`+LevelsChassis+`"}]}`),
		body(LevelsChassis, `{"@odata.id":"`+LevelsChassis+`","Model":"SYN-BOARD"}`),
		body("/redfish/v1/Managers", `{"@odata.id":"/redfish/v1/Managers","@odata.type":"#ManagerCollection.ManagerCollection",`+
			`"Members":[{"@odata.id":"/redfish/v1/Managers/Self"}]}`),
		body(LevelsImage, `{"@odata.id":"`+LevelsImage+`","Version":"`+image+`"}`)})
}
