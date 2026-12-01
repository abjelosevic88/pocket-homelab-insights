package intake

// Pocket Photos: the metadata of each photo and video in the person's own
// Immich library (when it was taken, photo or video, type, size, dimensions,
// camera, album names, favourite and the place rounded to 3 decimals, about
// 100 m), read through pocket:records. The app lists the photos taken in the
// last 24 months (at most 20,000, newest first; meta.window says so) and
// never sends the picture, a thumbnail, the file name, a caption or the
// people in it. The id is Immich's asset id, the one pocket://photos/photo/<id>
// names.
func init() {
	Declare(&Spec{
		App:    "photos",
		Name:   "Pocket Photos",
		AppID:  "pocket-photos",
		Reason: "Read when and where your photos and videos were taken, their type, size, camera and albums (never the pictures, file names, captions or people in them) each night, as a log of places and days",
		Area:   "Places and life log",
		Icon:   "image",
		Tables: []TableSpec{{Kind: "photo", Name: "photos", Path: "/?photo={id}", Date: "taken_at",
			Doc: "Photos and videos taken in the last 24 months (at most 20,000): when, type, size, camera, albums, favourite and place rounded to about 100 m; never the pictures",
			Cols: []Field{
				{Col: "taken_at", From: "taken_at"},
				{Col: "media_type", From: "media_type"},
				{Col: "mime", From: "mime"},
				{Col: "size_bytes", From: "size", Type: "BIGINT"},
				{Col: "width", From: "width", Type: "BIGINT"},
				{Col: "height", From: "height", Type: "BIGINT"},
				{Col: "camera_make", From: "camera_make"},
				{Col: "camera_model", From: "camera_model"},
				{Col: "albums", From: "albums[]", Type: "LIST"},
				{Col: "album_count", From: "albums[]", Type: "COUNT"},
				{Col: "favorite", From: "favorite", Type: "BOOLEAN"},
				{Col: "lat", From: "lat", Type: "DOUBLE"},
				{Col: "lng", From: "lng", Type: "DOUBLE"},
			}}},
		View: ViewSpec{Table: "photos", Title: "concat_ws(' · ', nullif(albums, ''), nullif(trim(concat_ws(' ', camera_make, camera_model)), ''))",
			Fallback: "Photo or video", Group: "media_type", Group2: "nullif(trim(concat_ws(' ', camera_make, camera_model)), '')", Group2Name: "By camera",
			Unit: "count", Measure: "Photos and videos taken", GroupTitle: "Photos or videos"},
	})
}
