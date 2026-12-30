//go:build windows

package device

import (
	"context"
	"cullsnap/internal/logger"
	"os"
	"strings"
	"testing"
	"time"
)

// mockPnP replaces the PnP cmdlets, which need real hardware, with functions of
// the same name. PowerShell resolves functions first, so the real detectScript
// runs unchanged in the real powershell.exe.
func mockPnP(devices string) string {
	return `
function Get-PnpDevice { param($Class, $Status, $ErrorAction) ` + devices + ` }
function Get-PnpDeviceProperty { param($InstanceId, $KeyName, $ErrorAction)
    if ($KeyName -eq 'DEVPKEY_Device_Parent' -and $InstanceId -like '*VID_04E8*') {
        [pscustomobject]@{ Data = 'USB\VID_04E8&PID_6860\R5CN123ABC' }
    }
}
function device($id, $name) { [pscustomobject]@{ InstanceId = $id; FriendlyName = $name } }
`
}

func runDetection(t *testing.T, script string) []Device {
	t.Helper()
	if err := logger.Init(os.DevNull); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := runPowerShell(ctx, script)
	if err != nil {
		t.Fatalf("detection script failed: %v", err)
	}
	devices, err := parseWPDDevices(out)
	if err != nil {
		t.Fatalf("cannot parse %q: %v", out, err)
	}
	return devices
}

func TestDetectScript(t *testing.T) {
	const (
		iphone  = `device 'USB\VID_05AC&PID_12A8\00008030AABBCC' 'Apple iPhone';`
		android = `device 'USB\VID_04E8&PID_6860&MI_00\6&1A2B3C&0&0000' 'Galaxy S24';`
		camera1 = `device 'USB\VID_04A9&PID_32D8\5&111&0&1' 'EOS R5';`
		camera2 = `device 'USB\VID_04A9&PID_32D8\5&111&0&2' 'EOS R5';`
		// A composite device whose parent cannot be read keeps its own ID.
		orphan = `device 'USB\VID_18D1&PID_4EE1&MI_00\6&77&0&0000' 'Pixel 9';`
		drive  = `device 'SWD\WPDBUSENUM\_??_USBSTOR#DISK' 'E:\';`
	)
	tests := []struct {
		name, devices string
		want          []Device
	}{
		{"none", ``, nil},
		{"no USB ID", drive, nil},
		{"iPhone", iphone, []Device{
			{Name: "Apple iPhone", Serial: "00008030AABBCC-05ac12a8", VendorID: "0x05ac", ProductID: "0x12a8", Type: "iphone", instanceID: `USB\VID_05AC&PID_12A8\00008030AABBCC`},
		}},
		{"composite Android", android, []Device{
			{Name: "Galaxy S24", Serial: "R5CN123ABC-04e86860", VendorID: "0x04e8", ProductID: "0x6860", Type: "android", instanceID: `USB\VID_04E8&PID_6860&MI_00\6&1A2B3C&0&0000`},
		}},
		{"composite without readable parent", orphan, []Device{
			{Name: "Pixel 9", Serial: "6&77&0&0000-18d14ee1", VendorID: "0x18d1", ProductID: "0x4ee1", Type: "android", instanceID: `USB\VID_18D1&PID_4EE1&MI_00\6&77&0&0000`},
		}},
		{"identical cameras stay separate", camera1 + camera2, []Device{
			{Name: "EOS R5", Serial: "5&111&0&1-04a932d8", VendorID: "0x04a9", ProductID: "0x32d8", Type: "camera", instanceID: `USB\VID_04A9&PID_32D8\5&111&0&1`},
			{Name: "EOS R5", Serial: "5&111&0&2-04a932d8", VendorID: "0x04a9", ProductID: "0x32d8", Type: "camera", instanceID: `USB\VID_04A9&PID_32D8\5&111&0&2`},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := runDetection(t, mockPnP(tt.devices)+detectScript)
			if len(got) != len(tt.want) {
				t.Fatalf("got %d devices %+v, want %d", len(got), got, len(tt.want))
			}
			for i := range got {
				got[i].DetectedAt = time.Time{}
				if got[i] != tt.want[i] {
					t.Errorf("device %d = %+v, want %+v", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestReconcile(t *testing.T) {
	if err := logger.Init(os.DevNull); err != nil {
		t.Fatal(err)
	}
	detector := &WindowsDetector{devices: map[string]Device{}}
	connects, disconnects := 0, 0
	detector.OnConnect(func(Device) { connects++ })
	detector.OnDisconnect(func(Device) { disconnects++ })

	first := time.Now()
	detector.reconcile([]Device{{Serial: "a", instanceID: "port 1", DetectedAt: first}, {Serial: "b"}})
	// Moved to another port between two polls: same device, new instance ID.
	detector.reconcile([]Device{{Serial: "a", instanceID: "port 2", DetectedAt: first.Add(time.Minute)}})

	if connects != 2 || disconnects != 1 {
		t.Errorf("connects = %d, disconnects = %d; want 2 and 1", connects, disconnects)
	}
	devices := detector.ConnectedDevices()
	if len(devices) != 1 || devices[0].instanceID != "port 2" || !devices[0].DetectedAt.Equal(first) {
		t.Errorf("devices = %+v, want only a on port 2, first seen at %v", devices, first)
	}
}

// TestParentProperty covers what the mocks cannot: that the real cmdlet accepts
// these arguments and that the property has this name.
func TestParentProperty(t *testing.T) {
	if err := logger.Init(os.DevNull); err != nil {
		t.Fatal(err)
	}
	out, err := runPowerShell(context.Background(), `
$ErrorActionPreference = 'Stop'
$dev = Get-PnpDevice -Status 'OK' | Where-Object InstanceId -like 'ACPI\*' | Select-Object -First 1
(Get-PnpDeviceProperty -InstanceId $dev.InstanceId -KeyName 'DEVPKEY_Device_Parent').Data`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `\`) {
		t.Fatalf("parent = %q, want a device instance ID", out)
	}
}
