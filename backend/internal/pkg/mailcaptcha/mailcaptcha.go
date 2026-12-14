// Package mailcaptcha protects user-initiated email sends.
package mailcaptcha

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	noise "math/rand/v2"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const (
	alphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	prefix   = "auth:mail-captcha:"
)

var bold, fontErr = opentype.Parse(gobold.TTF)

type Gate struct{ db *redis.Client }

func New(db *redis.Client) Gate { return Gate{db} }

func (g Gate) Issue(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	id := rand.Text()
	var code [5]byte
	rand.Read(code[:])
	for i, b := range code {
		code[i] = alphabet[int(b)%len(alphabet)]
	}
	img, err := render(string(code[:]))
	if err != nil || g.db == nil || g.db.Set(c.Request.Context(), prefix+id, code[:], 5*time.Minute).Err() != nil {
		unavailable(c)
		return
	}
	response.Success(c, gin.H{"id": id, "image": img})
}

func (g Gate) Require(c *gin.Context) {
	id, answer, _ := strings.Cut(c.GetHeader("X-Image-Captcha"), ".")
	if id != "" && len(id) <= 64 && len(answer) == 5 && g.db != nil {
		// Consume on every attempt, including a wrong answer or a concurrent retry.
		expected, err := g.db.GetDel(c.Request.Context(), prefix+id).Result()
		if err != nil && err != redis.Nil {
			unavailable(c)
			return
		}
		if err == nil && strings.EqualFold(expected, answer) {
			return
		}
	}
	c.Abort()
	response.ErrorWithDetails(c, http.StatusBadRequest, "图形验证码错误或已过期，请重新输入", "IMAGE_CAPTCHA_INVALID", nil)
}

func unavailable(c *gin.Context) {
	c.Abort()
	response.ErrorWithDetails(c, http.StatusServiceUnavailable, "图形验证码暂不可用", "IMAGE_CAPTCHA_UNAVAILABLE", nil)
}

func render(code string) (string, error) {
	if fontErr != nil {
		return "", fontErr
	}
	face, err := opentype.NewFace(bold, &opentype.FaceOptions{Size: 32, DPI: 72})
	if err != nil {
		return "", err
	}
	defer face.Close()
	img := image.NewRGBA(image.Rect(0, 0, 172, 56))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{240, 246, 255, 255}), image.Point{}, draw.Src)
	d := font.Drawer{Dst: img, Face: face}
	for i, ch := range code {
		d.Src = image.NewUniform(color.RGBA{uint8(noise.IntN(70)), uint8(40 + noise.IntN(55)), uint8(105 + noise.IntN(70)), 255})
		d.Dot = fixed.P(10+31*i+noise.IntN(5), 36+noise.IntN(9))
		d.DrawString(string(ch))
	}
	for range 3 {
		y, phase := 12+noise.IntN(32), noise.Float64()*6
		for x := 0; x < img.Bounds().Dx(); x++ {
			img.SetRGBA(x, y+int(9*math.Sin(float64(x)/24+phase)), color.RGBA{125, 162, 205, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}
