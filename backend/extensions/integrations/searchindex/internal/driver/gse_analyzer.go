package driver

import (
	"bytes"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/blevesearch/bleve/v2/analysis"
	"github.com/blevesearch/bleve/v2/analysis/token/lowercase"
	"github.com/blevesearch/bleve/v2/registry"
	"github.com/go-ego/gse"
)

const gseAnalyzerName = "gse"

var (
	gseRegOnce sync.Once
	gseOnce    sync.Once
	gseSeg     gse.Segmenter
	gseErr     error
)

func ensureGSERegistered() {
	gseRegOnce.Do(func() {
		registry.RegisterTokenizer(gseAnalyzerName, gseTokenizerConstructor)
		registry.RegisterAnalyzer(gseAnalyzerName, gseAnalyzerConstructor)
	})
}

func loadGSESegmenter() (*gse.Segmenter, error) {
	ensureGSERegistered()
	gseOnce.Do(func() {
		gseSeg = gse.Segmenter{
			SkipLog:  true,
			SkipPos:  true,
			AlphaNum: true,
		}
		gseErr = gseSeg.LoadDictEmbed("zh_s")
	})
	if gseErr != nil {
		return nil, gseErr
	}
	return &gseSeg, nil
}

type gseTokenizer struct {
	seg *gse.Segmenter
}

func gseTokenizerConstructor(_ map[string]any, _ *registry.Cache) (analysis.Tokenizer, error) {
	seg, err := loadGSESegmenter()
	if err != nil {
		return nil, err
	}
	return &gseTokenizer{seg: seg}, nil
}

func gseAnalyzerConstructor(_ map[string]any, cache *registry.Cache) (analysis.Analyzer, error) {
	tok, err := cache.TokenizerNamed(gseAnalyzerName)
	if err != nil {
		return nil, err
	}
	lower, err := cache.TokenFilterNamed(lowercase.Name)
	if err != nil {
		return nil, err
	}
	return &analysis.DefaultAnalyzer{
		Tokenizer:    tok,
		TokenFilters: []analysis.TokenFilter{lower},
	}, nil
}

func isCJKRune(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r)
}

func isWordRune(r rune) bool {
	return !isCJKRune(r) && (unicode.IsLetter(r) || unicode.IsNumber(r))
}

// Tokenize partitions UTF-8 text into contiguous Latin/numeric word runs and CJK runs.
// Non-CJK words are emitted whole (avoiding single-letter noise); CJK runs are segmented
// via go-ego/gse dictionary segmentation plus sub-terms/single CJK runes with exact byte offsets.
func (t *gseTokenizer) Tokenize(input []byte) analysis.TokenStream {
	if len(input) == 0 || t.seg == nil {
		return nil
	}
	out := make(analysis.TokenStream, 0, 16)
	pos := 1
	i := 0
	for i < len(input) {
		r, sz := utf8.DecodeRune(input[i:])
		if sz == 0 {
			break
		}
		switch {
		case isWordRune(r):
			start := i
			i += sz
			for i < len(input) {
				nr, nsz := utf8.DecodeRune(input[i:])
				if !isWordRune(nr) {
					break
				}
				i += nsz
			}
			out = append(out, &analysis.Token{
				Term:     bytes.Clone(input[start:i]),
				Start:    start,
				End:      i,
				Position: pos,
				Type:     analysis.AlphaNumeric,
			})
			pos++
		case isCJKRune(r):
			runStart := i
			i += sz
			for i < len(input) {
				nr, nsz := utf8.DecodeRune(input[i:])
				if !isCJKRune(nr) {
					break
				}
				i += nsz
			}
			run := input[runStart:i]
			segs := t.seg.Segment(run)
			for _, s := range segs {
				st, en := s.Start(), s.End()
				if st < 0 || en <= st || en > len(run) {
					continue
				}
				term := run[st:en]
				absStart, absEnd := runStart+st, runStart+en
				out = append(out, &analysis.Token{
					Term:     bytes.Clone(term),
					Start:    absStart,
					End:      absEnd,
					Position: pos,
					Type:     analysis.Ideographic,
				})
				if utf8.RuneCount(term) > 1 {
					// Emit dictionary sub-segments (search mode) and individual CJK characters
					// at the same position so compound phrases, sub-words, and single CJK chars match.
					emitted := map[string]struct{}{string(term): {}}
					for _, sub := range t.seg.ModeSegment(term, true) {
						sst, sen := sub.Start(), sub.End()
						if sst < 0 || sen <= sst || sen > len(term) {
							continue
						}
						subTerm := term[sst:sen]
						if _, dup := emitted[string(subTerm)]; dup {
							continue
						}
						emitted[string(subTerm)] = struct{}{}
						out = append(out, &analysis.Token{
							Term:     bytes.Clone(subTerm),
							Start:    absStart + sst,
							End:      absStart + sen,
							Position: pos,
							Type:     analysis.Ideographic,
						})
					}
					offset := absStart
					rem := term
					for len(rem) > 0 {
						_, rsz := utf8.DecodeRune(rem)
						ch := rem[:rsz]
						if _, dup := emitted[string(ch)]; !dup {
							emitted[string(ch)] = struct{}{}
							out = append(out, &analysis.Token{
								Term:     bytes.Clone(ch),
								Start:    offset,
								End:      offset + rsz,
								Position: pos,
								Type:     analysis.Ideographic,
							})
						}
						offset += rsz
						rem = rem[rsz:]
					}
				}
				pos++
			}
		default:
			i += sz
		}
	}
	return out
}
