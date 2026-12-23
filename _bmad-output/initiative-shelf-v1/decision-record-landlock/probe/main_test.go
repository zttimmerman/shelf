package main

import (
	"strings"
	"syscall"
	"testing"
)

func TestReasonIsDistinctPerErrno(t *testing.T) {
	cases := []struct {
		errno syscall.Errno
		want  string
	}{
		{syscall.ENOSYS, "built without CONFIG_SECURITY_LANDLOCK"},
		{syscall.EOPNOTSUPP, "not enabled at boot"},
		{syscall.EPERM, "seccomp filter"},
		{syscall.EINVAL, "unexpected error"},
	}
	seen := map[string]syscall.Errno{}
	for _, tc := range cases {
		got := reason(tc.errno)
		if !strings.Contains(got, tc.want) {
			t.Errorf("reason(%v) = %q, want it to contain %q", tc.errno, got, tc.want)
		}
		if prev, dup := seen[got]; dup {
			t.Errorf("reason(%v) and reason(%v) are both %q", tc.errno, prev, got)
		}
		seen[got] = tc.errno
	}
}

func TestErrnoName(t *testing.T) {
	cases := []struct {
		errno syscall.Errno
		want  string
	}{
		{syscall.ENOSYS, "ENOSYS, errno 38"},
		{syscall.EOPNOTSUPP, "EOPNOTSUPP, errno 95"},
		{syscall.EPERM, "EPERM, errno 1"},
		{syscall.EACCES, "EACCES, errno 13"},
		// Not in the name table: named by its message and its number.
		{syscall.ENOENT, "no such file or directory, errno 2"},
		// No message either: named by its number once.
		{syscall.Errno(4000), "errno 4000"},
	}
	for _, tc := range cases {
		if got := errnoName(tc.errno); got != tc.want {
			t.Errorf("errnoName(%d) = %q, want %q", int(tc.errno), got, tc.want)
		}
	}
}

// chunkReader returns a read callback that hands out the chunks one per
// call, then err (or end of file when err is nil).
func chunkReader(err error, chunks ...string) func([]byte) (int, error) {
	return func(b []byte) (int, error) {
		if len(chunks) == 0 {
			return 0, err
		}
		n := copy(b, chunks[0])
		chunks = chunks[1:]
		return n, nil
	}
}

func TestClassifySymbols(t *testing.T) {
	cases := []struct {
		name   string
		chunks []string
		err    error
		want   string
	}{
		{
			name: "only weak stubs",
			chunks: []string{
				"0000000000000000 T _stext\n" +
					"0000000000000000 W __x64_sys_landlock_create_ruleset\n" +
					"0000000000000000 W __ia32_sys_landlock_add_rule\n" +
					"0000000000000000 w __x64_sys_landlock_restrict_self\n",
			},
			want: "3 weak syscall stubs, no Landlock code: the kernel is built without Landlock",
		},
		{
			name: "some strong symbols",
			chunks: []string{
				"0000000000000000 W __x64_sys_landlock_create_ruleset\n" +
					"0000000000000000 T landlock_add_rule\n" +
					"0000000000000000 t hook_file_open_landlock\n" +
					"0000000000000000 D landlock_lsmid",
			},
			want: "4 Landlock symbols (1 weak): the kernel is built with Landlock",
		},
		{
			name:   "none",
			chunks: []string{"0000000000000000 T _stext\n0000000000000000 T do_sys_open\n"},
			want:   "no Landlock symbols listed",
		},
		{
			name: "empty file",
			want: "no Landlock symbols listed",
		},
		{
			name: "short and blank lines ignored",
			chunks: []string{
				"\nlandlock\nW landlock_add_rule\n0000000000000000 T LANDLOCK_UPPER [mod]\n",
			},
			want: "1 Landlock symbols (0 weak): the kernel is built with Landlock",
		},
		{
			name: "lines split across chunks",
			chunks: []string{
				"0000000000000000 T _stext\n0000000000000000 W __x64_sys_land",
				"lock_create_ruleset\n0000000000000000",
				" T landlock_add_",
				"rule\n",
			},
			want: "2 Landlock symbols (1 weak): the kernel is built with Landlock",
		},
		{
			name: "read error before any symbol",
			err:  syscall.EPERM,
			want: "unreadable: operation not permitted",
		},
		{
			name:   "read error after a symbol",
			chunks: []string{"0000000000000000 W __x64_sys_landlock_add_rule\n"},
			err:    syscall.EIO,
			want:   "1 weak syscall stubs, no Landlock code: the kernel is built without Landlock",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifySymbols(chunkReader(tc.err, tc.chunks...)); got != tc.want {
				t.Errorf("classifySymbols = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestUnavailable(t *testing.T) {
	for _, e := range []syscall.Errno{syscall.ENOSYS, syscall.EOPNOTSUPP, syscall.EPERM} {
		if !unavailable(e) {
			t.Errorf("unavailable(%v) = false, want true", e)
		}
	}
	for _, e := range []syscall.Errno{syscall.EINVAL, syscall.EFAULT, syscall.Errno(4000)} {
		if unavailable(e) {
			t.Errorf("unavailable(%v) = true, want false", e)
		}
	}
}
