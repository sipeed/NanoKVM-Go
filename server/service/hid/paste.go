package hid

import (
	"context"
	"errors"
	"time"

	"github.com/gin-gonic/gin"
	log "github.com/sirupsen/logrus"

	"NanoKVM-Server/proto"
)

const (
	pasteKeyDownHold      = 10 * time.Millisecond
	pastePostReleaseDelay = 25 * time.Millisecond

	pasteStoppedCode = -4
)

type Char struct {
	Modifiers int
	Code      int
}

type PasteReq struct {
	Content string `form:"content" validate:"required"`
	Id      string `form:"id"` // optional, see StopTyping
}

func (s *Service) Paste(c *gin.Context) {
	var req PasteReq
	var rsp proto.Response
	pasteSleep := s.pasteSleep
	if pasteSleep == nil {
		pasteSleep = time.Sleep
	}

	if err := proto.ParseFormRequest(c, &req); err != nil {
		rsp.ErrRsp(c, -1, "invalid arguments")
		return
	}

	if len(req.Content) > 1024 {
		rsp.ErrRsp(c, -2, "content too long")
		return
	}

	if req.Id != "" && !validTypingID(req.Id) {
		rsp.ErrRsp(c, -1, "invalid arguments")
		return
	}

	// The paste does not follow the request: a lost connection must not cut it short.
	ctx, done := TypingContext(context.Background(), req.Id)
	defer done()

	if !s.pasteMutex.LockContext(ctx) {
		rsp.ErrRsp(c, pasteStoppedCode, "paste stopped")
		return
	}
	defer s.pasteMutex.Unlock()
	routerInstalled := InputRouterSinkInstalled()
	if routerInstalled {
		defer func() {
			if err := s.hid.ReleaseInputSession(InternalInputSessionPaste, "paste complete"); err != nil {
				log.Debugf("release paste input session: %s", err)
			}
		}()
	}

	keyUp := []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}

	for _, char := range req.Content {
		key, ok := CharMap[char]
		if !ok {
			log.Debugf("unknown key '%c' (rune: %d)", char, char)
			continue
		}

		keyDown := []byte{byte(key.Modifiers), 0x00, byte(key.Code), 0x00, 0x00, 0x00, 0x00, 0x00}
		// Check for a stop only when it is this key's turn, and never between down and up.
		err := OneKeyPress(ctx, func() (err error) {
			if routerInstalled {
				if err = s.hid.RouteKeyPress(ctx, InternalInputSessionPaste, keyDown); err != nil {
					return err
				}
				pasteSleep(pasteKeyDownHold)
				err = s.hid.RouteKeyboardInput(InternalInputSessionPaste, keyUp)
				pasteSleep(pastePostReleaseDelay)
				return err
			}
			s.hid.withKeyboardLock(func() {
				if err = context.Cause(ctx); err != nil {
					return
				}
				_ = s.hid.writeHid0NoLock(keyDown)
				pasteSleep(pasteKeyDownHold)
				_ = s.hid.writeHid0NoLock(keyUp)
				pasteSleep(pastePostReleaseDelay)
			})
			return err
		})
		if errors.Is(err, ErrTypingStopped) {
			rsp.ErrRsp(c, pasteStoppedCode, "paste stopped")
			return
		}
		if err != nil {
			rsp.ErrRsp(c, -3, "paste failed")
			return
		}
	}

	rsp.OkRsp(c)
	log.Debugf("hid paste success, total %d characters processed", len(req.Content))
}

var CharMap = map[rune]Char{
	// Lowercase letters
	'a': {0, 4}, 'b': {0, 5}, 'c': {0, 6}, 'd': {0, 7}, 'e': {0, 8},
	'f': {0, 9}, 'g': {0, 10}, 'h': {0, 11}, 'i': {0, 12}, 'j': {0, 13},
	'k': {0, 14}, 'l': {0, 15}, 'm': {0, 16}, 'n': {0, 17}, 'o': {0, 18},
	'p': {0, 19}, 'q': {0, 20}, 'r': {0, 21}, 's': {0, 22}, 't': {0, 23},
	'u': {0, 24}, 'v': {0, 25}, 'w': {0, 26}, 'x': {0, 27}, 'y': {0, 28},
	'z': {0, 29},

	// Uppercase letters (Modifier 2 typically means Left Shift)
	'A': {2, 4}, 'B': {2, 5}, 'C': {2, 6}, 'D': {2, 7}, 'E': {2, 8},
	'F': {2, 9}, 'G': {2, 10}, 'H': {2, 11}, 'I': {2, 12}, 'J': {2, 13},
	'K': {2, 14}, 'L': {2, 15}, 'M': {2, 16}, 'N': {2, 17}, 'O': {2, 18},
	'P': {2, 19}, 'Q': {2, 20}, 'R': {2, 21}, 'S': {2, 22}, 'T': {2, 23},
	'U': {2, 24}, 'V': {2, 25}, 'W': {2, 26}, 'X': {2, 27}, 'Y': {2, 28},
	'Z': {2, 29},

	// Numbers
	'1': {0, 30}, '2': {0, 31}, '3': {0, 32}, '4': {0, 33}, '5': {0, 34},
	'6': {0, 35}, '7': {0, 36}, '8': {0, 37}, '9': {0, 38}, '0': {0, 39},

	// Shifted numbers / Symbols
	'!': {2, 30}, // Shift + 1
	'@': {2, 31}, // Shift + 2
	'#': {2, 32}, // Shift + 3
	'$': {2, 33}, // Shift + 4
	'%': {2, 34}, // Shift + 5
	'^': {2, 35}, // Shift + 6
	'&': {2, 36}, // Shift + 7
	'*': {2, 37}, // Shift + 8
	'(': {2, 38}, // Shift + 9
	')': {2, 39}, // Shift + 0

	// Other common characters
	'\n': {0, 40}, // Enter (Return)
	'\t': {0, 43}, // Tab
	' ':  {0, 44}, // Space
	'-':  {0, 45}, // Hyphen / Minus
	'=':  {0, 46}, // Equals
	'[':  {0, 47}, // Left Square Bracket
	']':  {0, 48}, // Right Square Bracket
	'\\': {0, 49}, // Backslash

	';':  {0, 51}, // Semicolon
	'\'': {0, 52}, // Apostrophe / Single Quote
	'`':  {0, 53}, // Grave Accent / Backtick
	',':  {0, 54}, // Comma
	'.':  {0, 55}, // Period / Dot
	'/':  {0, 56}, // Slash

	// Shifted symbols
	'_': {2, 45}, // Underscore (Shift + Hyphen)
	'+': {2, 46}, // Plus (Shift + Equals)
	'{': {2, 47}, // Left Curly Brace (Shift + Left Square Bracket)
	'}': {2, 48}, // Right Curly Brace (Shift + Right Square Bracket)
	'|': {2, 49}, // Pipe (Shift + Backslash)

	':': {2, 51}, // Colon (Shift + Semicolon)
	'"': {2, 52}, // Double Quote (Shift + Apostrophe)
	'~': {2, 53}, // Tilde (Shift + Grave Accent)
	'<': {2, 54}, // Less Than (Shift + Comma)
	'>': {2, 55}, // Greater Than (Shift + Period)
	'?': {2, 56}, // Question Mark (Shift + Slash)
}
