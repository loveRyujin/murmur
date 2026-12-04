package platform

import (
	"errors"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestFormatRunValue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    string
		wantErr error
	}{
		{
			name:  "simple windows drive path",
			input: `C:\Murmur\murmur.exe`,
			want:  `"C:\Murmur\murmur.exe"`,
		},
		{
			name:  "windows drive path with forward slashes",
			input: `d:/Murmur/murmur.exe`,
			want:  `"d:/Murmur/murmur.exe"`,
		},
		{
			name:  "windows path with spaces",
			input: `C:\Program Files\Murmur\murmur.exe`,
			want:  `"C:\Program Files\Murmur\murmur.exe"`,
		},
		{
			name:  "windows path with parentheses and unicode user",
			input: `C:\Users\李明 (Work)\AppData\Local\Programs\Murmur\murmur.exe`,
			want:  `"C:\Users\李明 (Work)\AppData\Local\Programs\Murmur\murmur.exe"`,
		},
		{
			name:  "windows UNC executable path",
			input: `\\fileserver\apps\Murmur\murmur.exe`,
			want:  `"\\fileserver\apps\Murmur\murmur.exe"`,
		},
		{
			name:  "posix absolute path during macOS preview",
			input: "/Applications/Murmur.app/Contents/MacOS/murmur",
			want:  `"/Applications/Murmur.app/Contents/MacOS/murmur"`,
		},
		{
			name:    "empty string",
			input:   "",
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "whitespace only",
			input:   "   ",
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "leading whitespace",
			input:   ` C:\Murmur\murmur.exe`,
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "trailing whitespace",
			input:   `C:\Murmur\murmur.exe `,
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "bare relative executable name",
			input:   "murmur.exe",
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "dot-relative windows path",
			input:   `.\murmur.exe`,
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "parent-relative windows path",
			input:   `..\Murmur\murmur.exe`,
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "dot-relative posix path",
			input:   "./murmur",
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "windows drive-relative path",
			input:   `C:murmur.exe`,
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "windows drive-relative nested path",
			input:   `C:.\Murmur\murmur.exe`,
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "non-letter drive prefix",
			input:   `1:\Murmur\murmur.exe`,
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "incomplete UNC server only",
			input:   `\\fileserver`,
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "incomplete UNC share without file",
			input:   `\\fileserver\apps`,
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "malformed triple-backslash UNC",
			input:   `\\\apps\murmur.exe`,
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "bare root slash",
			input:   "/",
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "embedded nul byte",
			input:   "C:\\Murmur\\murmur.exe\x00--evil",
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "embedded newline",
			input:   "C:\\Murmur\\murmur.exe\ncalc.exe",
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "embedded carriage return",
			input:   "C:\\Murmur\\murmur.exe\rcalc.exe",
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "embedded tab",
			input:   "C:\\Murmur\\\tmurmur.exe",
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "embedded DEL control char",
			input:   "C:\\Murmur\\murmur\x7f.exe",
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "embedded C1 control char",
			input:   "C:\\Murmur\\murmur\u0085.exe",
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "embedded double quote injection",
			input:   `C:\Murmur\murmur.exe" --evil`,
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "already quoted path rejected",
			input:   `"C:\Murmur\murmur.exe"`,
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "trailing backslash escapes closing quote",
			input:   `C:\Program Files\Murmur\`,
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "trailing forward slash",
			input:   "/Applications/Murmur/",
			wantErr: ErrInvalidAutoStartPath,
		},
		{
			name:    "invalid utf-8",
			input:   "C:\\Murmur\\\xffmurmur.exe",
			wantErr: ErrInvalidAutoStartPath,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := FormatRunValue(tt.input)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("FormatRunValue(%q) error = %v, want %v", tt.input, err, tt.wantErr)
				}
				if got != "" {
					t.Fatalf("FormatRunValue(%q) = %q on error, want empty string", tt.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("FormatRunValue(%q) unexpected error: %v", tt.input, err)
			}
			if got != tt.want {
				t.Fatalf("FormatRunValue(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestIsStartupApprovedData(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		data []byte
		want bool
	}{
		{
			name: "nil payload treated as approved",
			data: nil,
			want: true,
		},
		{
			name: "empty payload treated as approved",
			data: []byte{},
			want: true,
		},
		{
			name: "standard Windows enabled flag 0x02",
			data: []byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
			want: true,
		},
		{
			name: "standard Windows Task Manager disabled flag 0x03",
			data: []byte{0x03, 0x00, 0x00, 0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88},
			want: false,
		},
		{
			name: "single-byte odd disabled flag 0x01",
			data: []byte{0x01},
			want: false,
		},
		{
			name: "even flag 0x06 treated as approved",
			data: []byte{0x06, 0x00, 0x00, 0x00},
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := isStartupApprovedData(tt.data); got != tt.want {
				t.Fatalf("isStartupApprovedData(%x) = %v, want %v", tt.data, got, tt.want)
			}
		})
	}
}

func TestValidateAutoStartAppName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		wantErr error
	}{
		{
			name:  "default app name",
			input: DefaultAutoStartAppName,
		},
		{
			name:  "name with spaces and punctuation",
			input: "Murmur Monitor (Preview)",
		},
		{
			name:    "empty",
			input:   "",
			wantErr: ErrInvalidAutoStartAppName,
		},
		{
			name:    "whitespace only",
			input:   "   ",
			wantErr: ErrInvalidAutoStartAppName,
		},
		{
			name:    "leading whitespace",
			input:   " Murmur",
			wantErr: ErrInvalidAutoStartAppName,
		},
		{
			name:    "trailing whitespace",
			input:   "Murmur ",
			wantErr: ErrInvalidAutoStartAppName,
		},
		{
			name:    "embedded nul",
			input:   "Murmur\x00",
			wantErr: ErrInvalidAutoStartAppName,
		},
		{
			name:    "embedded control char",
			input:   "Murmur\nMonitor",
			wantErr: ErrInvalidAutoStartAppName,
		},
		{
			name:    "contains backslash",
			input:   `Software\Murmur`,
			wantErr: ErrInvalidAutoStartAppName,
		},
		{
			name:    "contains forward slash",
			input:   "Software/Murmur",
			wantErr: ErrInvalidAutoStartAppName,
		},
		{
			name:    "exceeds max length",
			input:   strings.Repeat("a", maxAutoStartAppNameLen+1),
			wantErr: ErrInvalidAutoStartAppName,
		},
		{
			name:    "invalid utf-8",
			input:   "Murmur\xff",
			wantErr: ErrInvalidAutoStartAppName,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateAutoStartAppName(tt.input)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("validateAutoStartAppName(%q) error = %v, want %v", tt.input, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("validateAutoStartAppName(%q) unexpected error: %v", tt.input, err)
			}
		})
	}
}

func TestAutoStartSupportedMatchesPlatform(t *testing.T) {
	t.Parallel()

	want := runtime.GOOS == "windows"
	if got := AutoStartSupported(); got != want {
		t.Fatalf("AutoStartSupported() = %v, want %v on %s", got, want, runtime.GOOS)
	}

	mgr := NewAutoStartManager(DefaultAutoStartAppName, `/Applications/Murmur/murmur`)
	if got := mgr.Supported(); got != want {
		t.Fatalf("mgr.Supported() = %v, want %v on %s", got, want, runtime.GOOS)
	}
}

func TestPreviewAutoStartManagerRoundTrip(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("preview adapter round-trip runs on non-Windows targets")
	}

	mgr := NewAutoStartManager(DefaultAutoStartAppName, `/Applications/Murmur App/murmur`)
	if mgr.Supported() {
		t.Fatal("preview adapter Supported() = true, want false")
	}

	enabled, err := mgr.Enabled()
	if err != nil {
		t.Fatalf("initial Enabled() error = %v", err)
	}
	if enabled {
		t.Fatal("initial Enabled() = true, want false")
	}

	// Disabling before ever enabling is an idempotent no-op.
	if err := mgr.SetEnabled(false); err != nil {
		t.Fatalf("initial SetEnabled(false) error = %v", err)
	}

	if err := mgr.SetEnabled(true); err != nil {
		t.Fatalf("SetEnabled(true) error = %v", err)
	}
	enabled, err = mgr.Enabled()
	if err != nil {
		t.Fatalf("Enabled() after enable error = %v", err)
	}
	if !enabled {
		t.Fatal("Enabled() after enable = false, want true")
	}

	if err := mgr.SetEnabled(false); err != nil {
		t.Fatalf("SetEnabled(false) error = %v", err)
	}
	enabled, err = mgr.Enabled()
	if err != nil {
		t.Fatalf("Enabled() after disable error = %v", err)
	}
	if enabled {
		t.Fatal("Enabled() after disable = true, want false")
	}
}

func TestAutoStartManagerRejectsInvalidInputs(t *testing.T) {
	t.Parallel()

	t.Run("invalid app name", func(t *testing.T) {
		t.Parallel()

		mgr := NewAutoStartManager("", `/Applications/Murmur/murmur`)
		if _, err := mgr.Enabled(); !errors.Is(err, ErrInvalidAutoStartAppName) {
			t.Fatalf("Enabled() error = %v, want %v", err, ErrInvalidAutoStartAppName)
		}
		if err := mgr.SetEnabled(true); !errors.Is(err, ErrInvalidAutoStartAppName) {
			t.Fatalf("SetEnabled(true) error = %v, want %v", err, ErrInvalidAutoStartAppName)
		}
		if err := mgr.SetEnabled(false); !errors.Is(err, ErrInvalidAutoStartAppName) {
			t.Fatalf("SetEnabled(false) error = %v, want %v", err, ErrInvalidAutoStartAppName)
		}
	})

	t.Run("invalid exec path on enable", func(t *testing.T) {
		t.Parallel()

		mgr := NewAutoStartManager(DefaultAutoStartAppName, `C:\Bad"Path\murmur.exe`)
		if err := mgr.SetEnabled(true); !errors.Is(err, ErrInvalidAutoStartPath) {
			t.Fatalf("SetEnabled(true) error = %v, want %v", err, ErrInvalidAutoStartPath)
		}
	})

	t.Run("relative exec path rejected on enable", func(t *testing.T) {
		t.Parallel()

		mgr := NewAutoStartManager(DefaultAutoStartAppName, `.\murmur.exe`)
		if err := mgr.SetEnabled(true); !errors.Is(err, ErrInvalidAutoStartPath) {
			t.Fatalf("SetEnabled(true) error = %v, want %v", err, ErrInvalidAutoStartPath)
		}
	})
}

func TestPreviewAutoStartManagerConcurrentAccess(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("preview adapter concurrency test runs on non-Windows targets")
	}

	mgr := NewAutoStartManager(DefaultAutoStartAppName, `/Applications/Murmur/murmur`)
	var wg sync.WaitGroup
	for worker := range 8 {
		wg.Go(func() {
			for i := range 50 {
				if err := mgr.SetEnabled((worker+i)%2 == 0); err != nil {
					t.Errorf("SetEnabled error: %v", err)
					return
				}
				if _, err := mgr.Enabled(); err != nil {
					t.Errorf("Enabled error: %v", err)
					return
				}
			}
		})
	}
	wg.Wait()
}
