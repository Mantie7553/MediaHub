package stream

import "github.com/Mantie7553/MediaHub/backend/internal/clients/aniskip"

// one stream from ffprobe -show_streams
type probeStream struct {
	Index     int    `json:"index"`
	CodecType string `json:"codec_type"`
	CodecName string `json:"codec_name"`
	PixFmt    string `json:"pix_fmt"` // a video's pixel format, for what the GPU can decode
	// a video's size in pixels
	Width  int `json:"width"`
	Height int `json:"height"`
	// a video's transfer function: smpte2084 (PQ) or arib-std-b67 (HLG) are HDR
	ColorTransfer string `json:"color_transfer"`
	Disposition   struct {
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
	Index    int    `json:"index"`
	Language string `json:"language"`
	Label    string `json:"label"`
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

// the two kinds of transcode of a video: its picture (with any burned in subtitle) and each of
// its audio tracks, played together as HLS renditions so changing the audio doesn't encode the
// picture again
const (
	kindVideo = "video"
	kindAudio = "audio"
)

// what a transcode contains, saved as stream.json in the transcode folder
type streamManifest struct {
	Kind       string  `json:"kind"`
	Source     string  `json:"source"`
	Duration   float64 `json:"duration"`
	VideoCodec string  `json:"video_codec"`
	PixFmt     string  `json:"pix_fmt,omitempty"` // "" in manifests saved before it was kept
	// the video's size, 0 when unknown (manifests saved before it was kept)
	Width  int  `json:"width"`
	Height int  `json:"height"`
	HDR    bool `json:"hdr"` // tone mapped to SDR
	// audio: the track encoded. video: -1, the audio comes from the audio transcodes
	AudioIndex    int             `json:"audio_index"`
	AudioLanguage string          `json:"audio_language"`
	BurnIndex     int             `json:"burn_index"` // subtitle drawn into the video, -1 for none
	Subtitles     []subtitleTrack `json:"subtitles"`
	// a text subtitle extracted from the source (see subcache), and the fonts attached to the
	// source. Empty to read the subtitle from the source itself
	BurnFile string `json:"burn_file,omitempty"`
	FontsDir string `json:"fonts_dir,omitempty"`
	// video: every audio track, the renditions of the master playlist
	Audio []audioTrack `json:"audio,omitempty"`
}

type languagePreferences struct {
	Audio    string
	Subtitle string
}

type audioResponse struct {
	Index    int    `json:"index"`
	Language string `json:"language"`
	Label    string `json:"label"`
	Name     string `json:"name"` // its name in the master playlist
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
	// the picture's transcode, which a switch of subtitle passes back as replaces
	Variant string `json:"variant"`
	// a subtitle that will be burned in once it's extracted from the file, -1 for none. The
	// stream plays without it meanwhile
	SubtitlePending int `json:"subtitle_pending"`
}

type skipResponse struct {
	Segments []aniskip.Segment `json:"segments"`
	Source   string            `json:"source,omitempty"` // chapters, aniskip or fingerprint
}
