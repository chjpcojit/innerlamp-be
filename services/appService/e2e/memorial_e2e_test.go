package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// do sends any method with an optional JSON body and bearer token, and returns the
// decoded envelope. (apiClient.post in login_e2e_test.go is POST-only.)
func (c *apiClient) do(method, path string, body any, bearer string) *apiResponse {
	c.t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		require.NoError(c.t, err)
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.baseURL+path, reader)
	require.NoError(c.t, err)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := c.http.Do(req)
	require.NoError(c.t, err)
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(c.t, err)

	res := &apiResponse{t: c.t, status: resp.StatusCode, header: resp.Header, contentType: resp.Header.Get("Content-Type"), raw: string(raw)}
	require.NoErrorf(c.t, json.Unmarshal(raw, &res.envelope), "%s %s %s: body is not the JSON envelope: %q", method, path, resp.Status, raw)
	return res
}

func memorialBody(name string) map[string]any {
	return map[string]any{
		"full_name": name, "relationship": "FATHER", "death_calendar": "solar", "death_date": "2015-03-04",
	}
}

// uploadPhoto sends multipart/form-data with exactly one file part named
// `photo`, the shape AC25 documents. The content type is sniffed by the server,
// so the part's declared type and filename do not matter.
func (c *apiClient) uploadPhoto(path, filename string, data []byte, bearer string) *apiResponse {
	c.t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("photo", filename)
	require.NoError(c.t, err)
	_, err = part.Write(data)
	require.NoError(c.t, err)
	require.NoError(c.t, w.Close())

	req, err := http.NewRequest(http.MethodPut, c.baseURL+path, &body)
	require.NoError(c.t, err)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+bearer)
	resp, err := c.http.Do(req)
	require.NoError(c.t, err)
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(c.t, err)

	res := &apiResponse{t: c.t, status: resp.StatusCode, header: resp.Header, contentType: resp.Header.Get("Content-Type"), raw: string(raw)}
	require.NoErrorf(c.t, json.Unmarshal(raw, &res.envelope), "PUT %s: body is not the JSON envelope: %q", path, raw)
	return res
}

// testPNG encodes a small but real PNG, so the upload path decodes and
// re-encodes an image instead of accepting arbitrary bytes.
func testPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 7), G: uint8(y * 7), B: 180, A: 255})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

type memorialData struct {
	ID             int64          `json:"id"`
	FullName       string         `json:"full_name"`
	Relationship   string         `json:"relationship"`
	DeathDate      *string        `json:"death_date"`
	DeathCalendar  string         `json:"death_calendar"`
	DeathDay       *int           `json:"death_day"`
	DeathMonth     *int           `json:"death_month"`
	DeathLeapMonth *bool          `json:"death_leap_month"`
	Note           *string        `json:"note"`
	PhotoURL       *string        `json:"photo_url"`
	Reminder       map[string]any `json:"reminder"`
}

// TestMemorialFlow_E2E drives the sổ giỗ chạp spec (docs/specs/features/memorial/,
// v1 CRUD and the photo routes) against the real binary and a fresh Postgres.
//
// What is here and not in the per-layer tests: that cmd/main.go wraps every
// memorial route in the access-token middleware, that ownership holds across
// real users and real DB rows, the 100-per-user cap from the running config,
// and the photo round trip through the storage emulator.
func TestMemorialFlow_E2E(t *testing.T) {
	baseURL, client, db := newE2EServerWithDB(t)
	api := &apiClient{t: t, baseURL: baseURL, http: client}

	routes := []struct{ method, path string }{
		{http.MethodPost, "/v1/memorials"},
		{http.MethodGet, "/v1/memorials"},
		{http.MethodGet, "/v1/memorials/1"},
		{http.MethodPut, "/v1/memorials/1"},
		{http.MethodDelete, "/v1/memorials/1"},
		{http.MethodPut, "/v1/memorials/1/photo"},
		{http.MethodDelete, "/v1/memorials/1/photo"},
	}

	t.Run("AC2: every route is behind the access-token middleware", func(t *testing.T) {
		api.t = t
		phone := api.registerUser()
		pair := api.login(phone, deviceA)

		for _, rt := range routes {
			var body any
			if rt.method == http.MethodPost || rt.method == http.MethodPut {
				body = memorialBody("x")
			}

			none := api.do(rt.method, rt.path, body, "")
			assert.Equal(t, http.StatusUnauthorized, none.status, "%s %s without a token: %s", rt.method, rt.path, none.raw)
			assert.Equal(t, "UNAUTHORIZED", none.errorCode())

			garbage := api.do(rt.method, rt.path, body, "not-a-jwt")
			assert.Equal(t, http.StatusUnauthorized, garbage.status, "%s %s with garbage", rt.method, rt.path)

			// A refresh token is a real, signed token but the wrong type.
			wrongType := api.do(rt.method, rt.path, body, pair.RefreshToken)
			assert.Equal(t, http.StatusUnauthorized, wrongType.status, "%s %s with a refresh token", rt.method, rt.path)
		}
	})

	t.Run("AC1/AC13-AC15/AC17/AC18/AC22: create, list, get, update, delete over real HTTP", func(t *testing.T) {
		api.t = t
		phone := api.registerUser()
		tok := api.login(phone, deviceA).AccessToken

		// A full solar date with a reminder.
		full := memorialBody("Nguyễn Văn A")
		full["death_calendar"] = "lunar" // typed as lunar; the client already converted to solar
		full["note"] = "nhớ ơn"
		full["reminder"] = map[string]any{"days_before": 3, "time": "07:00"}
		res := api.do(http.MethodPost, "/v1/memorials", full, tok)
		require.Equal(t, http.StatusCreated, res.status, res.raw)
		var first memorialData
		res.data(&first)
		assert.NotZero(t, first.ID)
		require.NotNil(t, first.DeathDate)
		assert.Equal(t, "2015-03-04", *first.DeathDate)
		assert.Equal(t, "lunar", first.DeathCalendar)
		assert.Nil(t, first.DeathDay)
		assert.Nil(t, first.PhotoURL, "a new entry has no photo")
		assert.Equal(t, map[string]any{"days_before": float64(3), "time": "07:00"}, first.Reminder)

		// AC34: the plan is written in the same transaction and never exposed.
		var nextAt, nextDate time.Time
		require.NoError(t, db.QueryRow(context.Background(),
			`SELECT next_reminder_at, next_anniversary_date FROM memorials WHERE id = $1`, first.ID).
			Scan(&nextAt, &nextDate))
		assert.False(t, nextDate.IsZero(), "a reminder has a plan")
		assert.True(t, nextAt.Equal(nextDate.AddDate(0, 0, -3)), "07:00 +07:00 is 00:00 UTC, three days before")

		// A year-unknown lunar date in a leap month.
		res = api.do(http.MethodPost, "/v1/memorials", map[string]any{
			"full_name": "Bà ngoại", "relationship": "GRANDMOTHER_MATERNAL", "death_calendar": "lunar",
			"death_day": 15, "death_month": 7, "death_leap_month": true,
		}, tok)
		require.Equal(t, http.StatusCreated, res.status, res.raw)
		var second memorialData
		res.data(&second)
		assert.Nil(t, second.DeathDate)
		assert.Equal(t, 15, *second.DeathDay)
		assert.True(t, *second.DeathLeapMonth)
		assert.Nil(t, second.Note)
		assert.Nil(t, second.Reminder)

		// AC13: newest first.
		res = api.do(http.MethodGet, "/v1/memorials", nil, tok)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		var list struct {
			Items []memorialData `json:"items"`
			Total int            `json:"total"`
		}
		res.data(&list)
		require.Len(t, list.Items, 2)
		assert.Equal(t, 2, list.Total)
		assert.Equal(t, second.ID, list.Items[0].ID)
		assert.Equal(t, first.ID, list.Items[1].ID)

		// AC14
		res = api.do(http.MethodGet, fmt.Sprintf("/v1/memorials/%d", first.ID), nil, tok)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		var got memorialData
		res.data(&got)
		assert.Equal(t, "Nguyễn Văn A", got.FullName)

		// AC18: PUT replaces; it can switch the date form and drop the reminder.
		res = api.do(http.MethodPut, fmt.Sprintf("/v1/memorials/%d", first.ID), map[string]any{
			"full_name": "Nguyễn Văn B", "relationship": "SPOUSE", "death_calendar": "solar", "death_day": 4, "death_month": 3,
		}, tok)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		var updated memorialData
		res.data(&updated)
		assert.Equal(t, first.ID, updated.ID)
		assert.Equal(t, "Nguyễn Văn B", updated.FullName)
		assert.Nil(t, updated.DeathDate)
		assert.Equal(t, 4, *updated.DeathDay)
		assert.Nil(t, updated.Note, "replacement: an omitted note is cleared")
		assert.Nil(t, updated.Reminder)
		var nullAt, nullDate *time.Time
		require.NoError(t, db.QueryRow(context.Background(),
			`SELECT next_reminder_at, next_anniversary_date FROM memorials WHERE id = $1`, first.ID).
			Scan(&nullAt, &nullDate))
		assert.Nil(t, nullAt, "AC35: no reminder clears the plan")
		assert.Nil(t, nullDate)

		// A new choice set through PUT is planned too (AC34).
		res = api.do(http.MethodPut, fmt.Sprintf("/v1/memorials/%d", first.ID), map[string]any{
			"full_name": "Nguyễn Văn B", "relationship": "SPOUSE", "death_calendar": "solar", "death_day": 4, "death_month": 3,
			"reminder": map[string]any{"days_before": 7, "time": "19:00"},
		}, tok)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		var replanned memorialData
		res.data(&replanned)
		assert.Equal(t, map[string]any{"days_before": float64(7), "time": "19:00"}, replanned.Reminder)
		require.NoError(t, db.QueryRow(context.Background(),
			`SELECT next_reminder_at, next_anniversary_date FROM memorials WHERE id = $1`, first.ID).
			Scan(&nextAt, &nextDate))
		vietnam, err := time.LoadLocation("Asia/Ho_Chi_Minh")
		require.NoError(t, err)
		assert.Equal(t, 19, nextAt.In(vietnam).Hour())
		assert.Equal(t, nextDate.AddDate(0, 0, -7).Format("2006-01-02"), nextAt.In(vietnam).Format("2006-01-02"))

		// AC22 + AC24: delete, then it is gone and a second delete is 404.
		res = api.do(http.MethodDelete, fmt.Sprintf("/v1/memorials/%d", first.ID), nil, tok)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		assert.True(t, res.envelope.Success)
		assert.Empty(t, res.envelope.Data, "AC22: no data on delete")

		res = api.do(http.MethodGet, fmt.Sprintf("/v1/memorials/%d", first.ID), nil, tok)
		assert.Equal(t, http.StatusNotFound, res.status)
		assert.Equal(t, "MEMORIAL_NOT_FOUND", res.errorCode())
		res = api.do(http.MethodDelete, fmt.Sprintf("/v1/memorials/%d", first.ID), nil, tok)
		assert.Equal(t, http.StatusNotFound, res.status)
	})

	t.Run("AC15/AC21/AC24: another user cannot see, change or delete it, and learns nothing", func(t *testing.T) {
		api.t = t
		owner := api.login(api.registerUser(), deviceA).AccessToken
		intruder := api.login(api.registerUser(), deviceA).AccessToken

		res := api.do(http.MethodPost, "/v1/memorials", memorialBody("Của chủ"), owner)
		require.Equal(t, http.StatusCreated, res.status, res.raw)
		var mine memorialData
		res.data(&mine)
		path := fmt.Sprintf("/v1/memorials/%d", mine.ID)

		missing := api.do(http.MethodGet, "/v1/memorials/999999999", nil, intruder)
		for _, rt := range []struct {
			method string
			body   any
		}{{http.MethodGet, nil}, {http.MethodPut, memorialBody("Hijacked")}, {http.MethodDelete, nil}} {
			res := api.do(rt.method, path, rt.body, intruder)
			assert.Equal(t, http.StatusNotFound, res.status, "%s someone else's: %s", rt.method, res.raw)
			assert.Equal(t, "MEMORIAL_NOT_FOUND", res.errorCode())
			assert.Equal(t, missing.raw, res.raw, "%s: byte-identical to an id that does not exist", rt.method)
		}

		res = api.do(http.MethodGet, "/v1/memorials", nil, intruder)
		var list struct {
			Items []memorialData `json:"items"`
		}
		res.data(&list)
		assert.Empty(t, list.Items, "the intruder's list holds none of the owner's rows")

		// The owner's row is exactly as it was.
		res = api.do(http.MethodGet, path, nil, owner)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		var still memorialData
		res.data(&still)
		assert.Equal(t, "Của chủ", still.FullName)
	})

	t.Run("AC3-AC12: validation names the field; unknown and server-owned fields are rejected", func(t *testing.T) {
		api.t = t
		tok := api.login(api.registerUser(), deviceA).AccessToken

		with := func(k string, v any) map[string]any {
			b := memorialBody("A")
			b[k] = v
			return b
		}
		cases := []struct {
			name  string
			body  map[string]any
			field string
		}{
			{"blank name", with("full_name", "  "), "full_name"},
			{"bad relationship", with("relationship", "UNCLE"), "relationship"},
			{"bad calendar", with("death_calendar", "x"), "death_calendar"},
			{"future death_date", with("death_date", "2999-01-01"), "death_date"},
			{"reminder lead not a choice", with("reminder", map[string]any{"days_before": 31, "time": "07:00"}), "reminder.days_before"},
			{"removed OS flag", with("add_to_os_reminder", true), "add_to_os_reminder"},
			{"removed reminder timezone", with("reminder", map[string]any{"days_before": 1, "time": "07:00", "timezone": "Asia/Ho_Chi_Minh"}), "timezone"},
		}
		for _, tc := range cases {
			res := api.do(http.MethodPost, "/v1/memorials", tc.body, tok)
			assert.Equal(t, http.StatusBadRequest, res.status, "%s: %s", tc.name, res.raw)
			assert.Equal(t, "VALIDATION_ERROR", res.errorCode(), tc.name)
			assert.Equal(t, tc.field, res.details()["field"], tc.name)
		}

		for _, k := range []string{"photo_url", "id", "user_id", "created_at", "next_reminder_at", "next_anniversary_date"} {
			res := api.do(http.MethodPost, "/v1/memorials", with(k, "x"), tok)
			assert.Equal(t, http.StatusBadRequest, res.status, "server-owned field %s must be rejected: %s", k, res.raw)
		}

		res := api.do(http.MethodGet, "/v1/memorials", nil, tok)
		var list struct {
			Items []memorialData `json:"items"`
		}
		res.data(&list)
		assert.Empty(t, list.Items, "no rejected request stored anything")
	})

	t.Run("AC11: the 101st memorial is refused with 409, per user", func(t *testing.T) {
		api.t = t
		tok := api.login(api.registerUser(), deviceA).AccessToken
		other := api.login(api.registerUser(), deviceA).AccessToken

		for i := 0; i < 100; i++ {
			res := api.do(http.MethodPost, "/v1/memorials", memorialBody(fmt.Sprint("m", i)), tok)
			require.Equal(t, http.StatusCreated, res.status, "create #%d: %s", i+1, res.raw)
		}
		res := api.do(http.MethodPost, "/v1/memorials", memorialBody("one too many"), tok)
		assert.Equal(t, http.StatusConflict, res.status, res.raw)
		assert.Equal(t, "MEMORIAL_LIMIT_REACHED", res.errorCode())

		res = api.do(http.MethodPost, "/v1/memorials", memorialBody("someone else is unaffected"), other)
		assert.Equal(t, http.StatusCreated, res.status, res.raw)
	})

	t.Run("AC25-AC32: upload, replace, read and remove a photo over real HTTP", func(t *testing.T) {
		api.t = t
		tok := api.login(api.registerUser(), deviceA).AccessToken

		res := api.do(http.MethodPost, "/v1/memorials", memorialBody("Có di ảnh"), tok)
		require.Equal(t, http.StatusCreated, res.status, res.raw)
		var m memorialData
		res.data(&m)
		assert.Nil(t, m.PhotoURL)
		photoPath := fmt.Sprintf("/v1/memorials/%d/photo", m.ID)

		// AC25: the upload stores the object and returns the full memorial with a
		// signed URL.
		up := api.uploadPhoto(photoPath, "di-anh.png", testPNG(t, 16, 16), tok)
		require.Equal(t, http.StatusOK, up.status, up.raw)
		var withPhoto memorialData
		up.data(&withPhoto)
		require.NotNil(t, withPhoto.PhotoURL, "AC25: upload returns photo_url")
		decoded, err := url.PathUnescape(*withPhoto.PhotoURL)
		require.NoError(t, err)
		assert.Contains(t, decoded, "memorials/")

		// AC16 photo branch: a read returns the same stored photo.
		res = api.do(http.MethodGet, fmt.Sprintf("/v1/memorials/%d", m.ID), nil, tok)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		var read memorialData
		res.data(&read)
		require.NotNil(t, read.PhotoURL)
		assert.Equal(t, *withPhoto.PhotoURL, *read.PhotoURL)

		// AC29: a replacement is a new object, so its URL differs.
		up = api.uploadPhoto(photoPath, "di-anh-2.png", testPNG(t, 24, 24), tok)
		require.Equal(t, http.StatusOK, up.status, up.raw)
		var replaced memorialData
		up.data(&replaced)
		require.NotNil(t, replaced.PhotoURL)
		assert.NotEqual(t, *withPhoto.PhotoURL, *replaced.PhotoURL, "AC29: the object name is always new")

		// AC18: replacing the fields keeps the photo.
		res = api.do(http.MethodPut, fmt.Sprintf("/v1/memorials/%d", m.ID), memorialBody("Đổi tên"), tok)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		var renamed memorialData
		res.data(&renamed)
		assert.Equal(t, "Đổi tên", renamed.FullName)
		require.NotNil(t, renamed.PhotoURL, "AC18: PUT of the fields does not drop the photo")

		// AC27: the content type is sniffed, so a text file named .png is refused.
		up = api.uploadPhoto(photoPath, "not-an-image.png", []byte("plain text, not an image"), tok)
		assert.Equal(t, http.StatusUnsupportedMediaType, up.status, up.raw)
		assert.Equal(t, "PHOTO_UNSUPPORTED_TYPE", up.errorCode())

		// AC28: no photo part is a validation error naming the part.
		empty := api.do(http.MethodPut, photoPath, nil, tok)
		assert.Equal(t, http.StatusBadRequest, empty.status, empty.raw)
		assert.Equal(t, "VALIDATION_ERROR", empty.errorCode())
		assert.Equal(t, "photo", empty.details()["field"])

		// AC26: a file over 5 MB is refused before storage.
		tooBig := api.uploadPhoto(photoPath, "big.png", bytes.Repeat([]byte{0x89}, 7<<20), tok)
		assert.Equal(t, http.StatusRequestEntityTooLarge, tooBig.status, tooBig.raw)
		assert.Equal(t, "PHOTO_TOO_LARGE", tooBig.errorCode())

		// AC31: a stranger's 7 MB upload answers 404, not 413 — the ownership check
		// runs before the body is read, so the route cannot be used to fill the bucket.
		stranger := api.login(api.registerUser(), deviceA).AccessToken
		probe := api.uploadPhoto(photoPath, "big.png", bytes.Repeat([]byte{0x89}, 7<<20), stranger)
		assert.Equal(t, http.StatusNotFound, probe.status, probe.raw)
		assert.Equal(t, "MEMORIAL_NOT_FOUND", probe.errorCode())

		// AC30: removing clears the photo; removing again is still 200.
		res = api.do(http.MethodDelete, photoPath, nil, tok)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		var removed memorialData
		res.data(&removed)
		assert.Nil(t, removed.PhotoURL, "AC30: photo_url is null after removal")
		res = api.do(http.MethodDelete, photoPath, nil, tok)
		require.Equal(t, http.StatusOK, res.status, res.raw)

		// AC23 photo branch: deleting the entry takes its photo with it; the entry
		// itself is then a plain 404.
		up = api.uploadPhoto(photoPath, "di-anh-3.png", testPNG(t, 8, 8), tok)
		require.Equal(t, http.StatusOK, up.status, up.raw)
		res = api.do(http.MethodDelete, fmt.Sprintf("/v1/memorials/%d", m.ID), nil, tok)
		require.Equal(t, http.StatusOK, res.status, res.raw)
		res = api.do(http.MethodGet, fmt.Sprintf("/v1/memorials/%d", m.ID), nil, tok)
		assert.Equal(t, http.StatusNotFound, res.status)
	})
}
