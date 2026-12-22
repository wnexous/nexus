// film turns the pictures of a live screen into video. It reads JPEGs and
// writes a frame of H.264 for each one, at once: nothing waits for the next.
//
// In: 4 bytes of size, the most significant first, and a JPEG. Two sizes are
// no picture: 0 asks that the next frame be whole, and 1 for the last picture
// once more, finer, as when a screen is still. Out, for each picture and each
// 1: 4 bytes of size and a frame, with a byte in front that is 1 for a whole
// one and 0 for one that says only what changed. A size of 0 is no frame, of
// a picture that couldn't be read. It ends when its input does.
//
// x264, which it is built with, is under the GPL, version 2 or later, and so
// is the program that comes out.
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <turbojpeg.h>
#include <x264.h>

static void die(const char *why) { fprintf(stderr, "film: %s\n", why); exit(1); }

static int number(uint32_t *n) {
	unsigned char b[4];
	if (fread(b, 1, 4, stdin) != 4) return 0;
	*n = (uint32_t)b[0] << 24 | b[1] << 16 | b[2] << 8 | b[3];
	return 1;
}

static void none(void) {
	if (fwrite("\0\0\0\0", 1, 4, stdout) != 4 || fflush(stdout)) exit(0);
}

// How much is lost, from 0 for nothing: while the screen moves, and when it is still.
#define MOVING 26
#define STILL 17

int main(void) {
	tjhandle in = tjInitDecompress(), again = tjInitCompress();
	unsigned char *jpeg = NULL, *rgb = NULL;
	size_t room = 0;
	x264_t *film = NULL;
	x264_param_t p;
	x264_picture_t pic, seen;
	int w = 0, h = 0, whole = 0;
	int64_t count = 0;
	uint32_t size;
	while (number(&size)) {
		if (!size) { whole = 1; continue; }
		int finer = size == 1;
		if (finer && !film) { none(); continue; }
		if (!finer) {
			if (size > 64 << 20) die("a picture too big");
			if (size > room && !(jpeg = realloc(jpeg, room = size))) die("no memory");
			if (fread(jpeg, 1, size, stdin) != size) return 0;
			int pw, ph, sub, space;
			if (tjDecompressHeader3(in, jpeg, size, &pw, &ph, &sub, &space)) { none(); continue; }
			if (pw > 8192 || ph > 8192 || pw < 2 || ph < 2) { none(); continue; }
			if (pw != w || ph != h) {
				if (film) { x264_encoder_close(film); x264_picture_clean(&pic); }
				w = pw; h = ph;
				if (x264_param_default_preset(&p, "superfast", "zerolatency")) die("no such preset");
				p.i_log_level = X264_LOG_ERROR;
				p.i_width = w + w % 2; p.i_height = h + h % 2; // H.264 has only even sizes
				p.i_csp = X264_CSP_I420;
				p.i_threads = 1; p.b_sliced_threads = 0;
				p.i_fps_num = 60; p.i_fps_den = 1; p.b_vfr_input = 0;
				p.i_keyint_max = X264_KEYINT_MAX_INFINITE; p.i_scenecut_threshold = 0;
				p.b_annexb = 1; p.b_repeat_headers = 1;
				p.rc.i_rc_method = X264_RC_CRF; p.rc.f_rf_constant = MOVING;
				// No more than 8 Mbit/s, on a page that is a video itself.
				p.rc.i_vbv_max_bitrate = 8000; p.rc.i_vbv_buffer_size = 8000;
				// The colors of a JPEG.
				p.vui.b_fullrange = 1; p.vui.i_colmatrix = 6; p.vui.i_colorprim = 1; p.vui.i_transfer = 13;
				if (!(film = x264_encoder_open(&p))) die("the encoder didn't open");
				if (x264_picture_alloc(&pic, p.i_csp, p.i_width, p.i_height)) die("no memory");
				for (int i = 0; i < 3; i++) memset(pic.img.plane[i], i ? 128 : 0, (size_t)pic.img.i_stride[i] * (i ? p.i_height / 2 : p.i_height));
				free(rgb); rgb = NULL;
			}
			int ok;
			if (sub == TJSAMP_420) ok = !tjDecompressToYUVPlanes(in, jpeg, size, pic.img.plane, w, pic.img.i_stride, h, TJFLAG_FASTDCT);
			else {
				if (!rgb && !(rgb = malloc((size_t)w * h * 3))) die("no memory");
				ok = !tjDecompress2(in, jpeg, size, rgb, w, 0, h, TJPF_RGB, TJFLAG_FASTDCT) &&
				     !tjEncodeYUVPlanes(again, rgb, w, 0, h, TJPF_RGB, pic.img.plane, pic.img.i_stride, TJSAMP_420, TJFLAG_FASTDCT);
			}
			if (!ok && tjGetErrorCode(in) == TJERR_FATAL) { none(); continue; }
		}
		pic.i_pts = count++;
		pic.i_type = whole ? X264_TYPE_IDR : X264_TYPE_AUTO;
		whole = 0;
		if (finer) { p.rc.f_rf_constant = STILL; x264_encoder_reconfig(film, &p); }
		x264_nal_t *nal;
		int nals, bytes = x264_encoder_encode(film, &nal, &nals, &pic, &seen);
		if (bytes < 0) die("a frame wasn't made");
		if (finer) { p.rc.f_rf_constant = MOVING; x264_encoder_reconfig(film, &p); }
		if (!bytes) { none(); continue; }
		uint32_t n = bytes + 1;
		unsigned char head[5] = {n >> 24, n >> 16, n >> 8, n, seen.b_keyframe != 0};
		if (fwrite(head, 1, 5, stdout) != 5 || fwrite(nal[0].p_payload, 1, bytes, stdout) != (size_t)bytes || fflush(stdout)) break;
	}
	return 0;
}
