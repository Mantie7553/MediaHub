package stream

import "github.com/Mantie7553/MediaHub/backend/internal/clients/aniskip"

// one stream from ffprobe -show_streams
type probeStream struct {
	Index     int    `json:"index"`
	CodecType string `json:"codec_type"`
	CodecName string `json:"codec_name"`
	// a video's size in pixels
	Width       int `json:"width"`
	Height      int `json:"height"`
	Disposition struct {
		Default int `json:"default"`
		Forced  int `json:"forced"`
	} `json:"disposition"`
	Tags struct {
		Language string `json:"language"`
		Title    string `json:"title"`
		Filename string `json:"filename"` // attachments
		Mimetype string `json:"mimetype"`
	} `json:"tags"`
}

// one chapter from ffprobe -show_chapters
type probeChapter struct {
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
	Tags      struct {
		Title string `json:"title"`
	} `json:"tags"`
}

type probeOutput struct {
	Streams  []probeStream  `json:"streams"`
	Chapters []probeChapter `json:"chapters"`
	Format   struct {
		Duration string `json:"duration"`
	} `json:"format"`
}

// what ffprobe says about a media file
type probeResult struct {
	Streams  []probeStream
	Chapters []probeChapter
	Duration float64 // seconds
}

type audioTrack struct {
	Index    int
	Language string
	Label    string
}

// subtitle track, burned into the video when chosen: a text one (SRT, ASS) drawn by libass,
// or an image one (PGS, VobSub) laid over the video
type subtitleTrack struct {
	Index       int    `json:"index"`
	SubIndex    int    `json:"sub_index"` // position among the file's subtitle streams, for libass
	Image       bool   `json:"image"`
	Language    string `json:"language"`
	Label       string `json:"label"`
	Title       string `json:"title"`
	Forced      bool   `json:"forced"`
	FileDefault bool   `json:"file_default"`
}

// what a transcode contains, saved as stream.json in the transcode folder
type streamManifest struct {
	Source     string  `json:"source"`
	Duration   float64 `json:"duration"`
	VideoCodec string  `json:"video_codec"`
	// the video's size, 0 when unknown (manifests saved before it was kept)
	Width         int             `json:"width"`
	Height        int             `json:"height"`
	AudioIndex    int             `json:"audio_index"`
	AudioLanguage string          `json:"audio_language"`
	BurnIndex     int             `json:"burn_index"` // subtitle drawn into the video, -1 for none
	Subtitles     []subtitleTrack `json:"subtitles"`
}

type languagePreferences struct {
	Audio    string
	Subtitle string
}

type audioResponse struct {
	Index    int    `json:"index"`
	Language string `json:"language"`
	Label    string `json:"label"`
	Selected bool   `json:"selected"`
}

type subtitleResponse struct {
	Index    int    `json:"index"`
	Language string `json:"language"`
	Label    string `json:"label"`
	Default  bool   `json:"default"`
}

type streamResponse struct {
	Playlist  string             `json:"playlist"`
	Audio     []audioResponse    `json:"audio"`
	Subtitles []subtitleResponse `json:"subtitles"`
	Burned    int                `json:"burned"` // the subtitle burned into this stream, -1 for none
}

type skipResponse struct {
	Segments []aniskip.Segment `json:"segments"`
	Source   string            `json:"source,omitempty"` // chapters, aniskip or fingerprint
}
