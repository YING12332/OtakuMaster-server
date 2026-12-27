package cloud

import (
	"bytes"
	"database/sql"
	"time"

	"github.com/HugoSmits86/nativewebp"
)

const maxAvatarBytes = 512 << 10

// A single small BLOB per account keeps replacements and their profile
// versions atomic. Account snapshots already include this SQLite database.
func putAvatar(r *request) any {
	r.limit("avatar"+r.uid, 10, time.Minute)
	files, _ := r.multipart("image", "", maxAvatarBytes, 1)
	img, code := decodeStaticImage(files[0], 256, 256)
	if code == "UNSUPPORTED_MEDIA_TYPE" {
		fail(415, code)
	}
	if code != "" {
		fail(422, code)
	}
	var out bytes.Buffer
	must(nativewebp.Encode(&out, img, &nativewebp.Options{CompressionLevel: nativewebp.BestSpeed}))
	if out.Len() > maxAvatarBytes {
		tooLarge(maxAvatarBytes)
	}
	r.diskCheck(int64(out.Len()))
	_, err := r.tx.Exec("INSERT INTO avatars(uid,image) VALUES(?,?) ON CONFLICT(uid) DO UPDATE SET image=excluded.image", r.uid, out.Bytes())
	must(err)
	r.actor["avatarVersion"] = hash(out.Bytes())
	r.save("user", r.uid, r.actor)
	return profile(r.actor)
}

func getAvatar(r *request) any {
	r.queries("")
	var data []byte
	err := r.tx.QueryRow("SELECT image FROM avatars WHERE uid=?", r.uid).Scan(&data)
	if err == sql.ErrNoRows {
		fail(404, "NOT_FOUND")
	}
	must(err)
	r.Header("X-Avatar-Version", str(r.actor["avatarVersion"]))
	r.Header("X-Content-Type-Options", "nosniff")
	return func() { r.Data(200, "image/webp", data) }
}

func deleteAvatar(r *request) any {
	_, err := r.tx.Exec("DELETE FROM avatars WHERE uid=?", r.uid)
	must(err)
	delete(r.actor, "avatarVersion")
	r.save("user", r.uid, r.actor)
	return nil
}
