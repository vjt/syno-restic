package restic

// Which paths a backup leaves out, decided as restic decides it, so a walk of the
// sources (the ACL dump) visits exactly what the backup stores.
//
// match, list and preparePattern are restic 0.20.0's internal/filter, ported:
//
// Copyright (c) 2014, Alexander Neumann <alexander@bumpern.de>
// All rights reserved.
//
// Redistribution and use in source and binary forms, with or without
// modification, are permitted provided that the following conditions are met:
//
//   - Redistributions of source code must retain the above copyright notice, this
//     list of conditions and the following disclaimer.
//
//   - Redistributions in binary form must reproduce the above copyright notice,
//     this list of conditions and the following disclaimer in the documentation
//     and/or other materials provided with the distribution.
//
// THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS"
// AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE
// IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE
// DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE LIABLE
// FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL
// DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR
// SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER
// CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY,
// OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
// OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vjt/syno-restic/internal/config"
)

// cacheTag and cacheSignature are what --exclude-caches looks for: a directory
// holding a CACHEDIR.TAG that starts with the signature keeps only itself and the tag.
const (
	cacheTag       = "CACHEDIR.TAG"
	cacheSignature = "Signature: 8a477f597d28d172789f06886806bc55"
)

// excludes is every --exclude a backup of plan passes, in order.
func excludes(plan *config.Plan) []string {
	return append(slices.Clone(fixedExcludes), plan.Excludes...)
}

// Excluder answers, for one plan, what restic's --exclude and --exclude-caches
// leave out of its backup.
type Excluder struct {
	patterns []pattern
}

// NewExcluder returns the Excluder for the excludes a backup of plan passes.
func NewExcluder(plan *config.Plan) *Excluder {
	var e Excluder
	for _, p := range excludes(plan) {
		if p != "" {
			e.patterns = append(e.patterns, preparePattern(p))
		}
	}
	return &e
}

// Excluded reports whether an exclude pattern matches path, the absolute path
// restic sees. restic does not descend into an excluded directory. A malformed
// pattern matches nothing, as in restic, which only warns about it.
func (e *Excluder) Excluded(path string) bool {
	matched, err := list(e.patterns, path)
	return err == nil && matched
}

// CacheTagged reports whether --exclude-caches empties dir (a path on disk): restic
// then keeps the directory and its CACHEDIR.TAG, and nothing else in it.
func CacheTagged(dir string) bool {
	f, err := os.Open(filepath.Join(dir, cacheTag))
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, len(cacheSignature))
	if _, err := io.ReadFull(f, buf); err != nil {
		return false
	}
	return bytes.Equal(buf, []byte(cacheSignature))
}

type patternPart struct {
	pattern  string // First is "/" for absolute pattern; "" for "**".
	isSimple bool
}

type pattern struct {
	parts     []patternPart
	isNegated bool
}

func preparePattern(patternStr string) pattern {
	var negate bool
	if patternStr[0] == '!' {
		negate = true
		patternStr = patternStr[1:]
	}
	pathParts := splitPath(filepath.Clean(patternStr))
	parts := make([]patternPart, len(pathParts))
	for i, part := range pathParts {
		isSimple := !strings.ContainsAny(part, "\\[]*?")
		// Replace "**" with the empty string to get faster comparisons
		// (length-check only) in hasDoubleWildcard.
		if part == "**" {
			part = ""
		}
		parts[i] = patternPart{part, isSimple}
	}
	return pattern{parts, negate}
}

// splitPath splits p into path components. Assuming p has been Cleaned, no
// component will be empty. For absolute paths, the first component is "/".
func splitPath(p string) []string {
	parts := strings.Split(filepath.ToSlash(p), "/")
	if parts[0] == "" {
		parts[0] = "/"
	}
	return parts
}

func hasDoubleWildcard(list pattern) (ok bool, pos int) {
	for i, item := range list.parts {
		if item.pattern == "" {
			return true, i
		}
	}
	return false, 0
}

func match(pat pattern, strs []string) (bool, error) {
	if ok, pos := hasDoubleWildcard(pat); ok {
		// gradually expand '**' into separate wildcards
		newPat := make([]patternPart, len(strs))
		// copy static prefix once
		copy(newPat, pat.parts[:pos])
		for i := 0; i <= len(strs)-len(pat.parts)+1; i++ {
			// limit to static prefix and already appended '*'
			newPat := newPat[:pos+i]
			// in the first iteration the wildcard expands to nothing
			if i > 0 {
				newPat[pos+i-1] = patternPart{"*", false}
			}
			newPat = append(newPat, pat.parts[pos+1:]...)
			matched, err := match(pattern{newPat, pat.isNegated}, strs)
			if err != nil {
				return false, err
			}
			if matched {
				return true, nil
			}
		}
		return false, nil
	}

	if len(pat.parts) == 0 && len(strs) == 0 {
		return true, nil
	}
	// an empty pattern never matches a non-empty path
	if len(pat.parts) == 0 {
		return false, nil
	}
	if len(pat.parts) <= len(strs) {
		minOffset := 0
		maxOffset := len(strs) - len(pat.parts)
		// special case absolute patterns
		if pat.parts[0].pattern == "/" {
			maxOffset = 0
		} else if strs[0] == "/" {
			// skip absolute path marker if pattern is not rooted
			minOffset = 1
		}
	outer:
		for offset := maxOffset; offset >= minOffset; offset-- {
			for i, v := range slices.Backward(pat.parts) {
				var ok bool
				if v.isSimple {
					ok = v.pattern == strs[offset+i]
				} else {
					var err error
					ok, err = filepath.Match(v.pattern, strs[offset+i])
					if err != nil {
						return false, err
					}
				}
				if !ok {
					continue outer
				}
			}
			return true, nil
		}
	}
	return false, nil
}

// list reports whether str matches one of the patterns. Patterns prefixed by "!"
// are negated: any path excluded by a previous pattern is included again.
func list(patterns []pattern, str string) (matched bool, err error) {
	if len(patterns) == 0 || str == "" {
		return false, nil
	}
	strs := splitPath(str)
	hasNegatedPattern := false
	for _, pat := range patterns {
		hasNegatedPattern = hasNegatedPattern || pat.isNegated
	}
	for _, pat := range patterns {
		m, err := match(pat, strs)
		if err != nil {
			return false, err
		}
		if pat.isNegated {
			matched = matched && !m
		} else {
			matched = matched || m
			if matched && !hasNegatedPattern {
				// without negative patterns the result cannot change any more
				break
			}
		}
	}
	return matched, nil
}
