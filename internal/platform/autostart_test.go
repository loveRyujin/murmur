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
			name:  "simple windows path",
			input: `C:\Murmur\murmur.exe`,
			want:  `"C:\Murmur\murmur.exe"`,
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
			name:  "posix path during macOS preview",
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
