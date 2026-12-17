# Test fixtures

All tiny and synthetic (no real photos). Regenerate with ffmpeg and exiftool:

- `photo.jpg`: `ffmpeg -f lavfi -i testsrc=size=640x480 -frames:v 1 -q:v 8 photo.jpg`, then `exiftool -DateTimeOriginal="2024-05-17 14:30:05" -Make=TestCam -Model="TC-1" -LensModel="50mm F1.8" -ISO=400 -FNumber=2.8 -ExposureTime=0.004 -FocalLength=50 -GPSLatitude=-23.5 -GPSLatitudeRef=S -GPSLongitude=-46.6 -GPSLongitudeRef=W photo.jpg`.
- `portrait.jpg`: a 160x120 `testsrc` JPEG with `exiftool -Orientation#=6`.
- `clip.mp4`: `ffmpeg -f lavfi -i testsrc=size=160x120:rate=10:duration=2 -c:v libx264 -pix_fmt yuv420p -crf 35 clip.mp4`.
- `short-dnxhr.mov`: a 0.1 s clip in DNxHR (a codec browsers cannot play, shorter than the 1 s frame position): `ffmpeg -f lavfi -i "color=c=gray:size=256x120:rate=10:duration=0.1,format=yuv422p" -c:v dnxhd -profile:v dnxhr_lb short-dnxhr.mov`.
- `sample.arw`: not a real raw. A hand-written little-endian TIFF whose IFD0 has a 4x4 gray strip as the "raw data" and the tags JPEGInterchangeFormat/Length (0x0201/0x0202) pointing at a 320x240 `testsrc` JPEG appended after it, which exiftool reports as `PreviewImage` for a `.arw` name. Then `exiftool -DateTimeOriginal="2023-01-02 03:04:05" -Make=SONY -Model=ILCE-TEST sample.arw`. The tests only need exiftool to find `PreviewImage`, the date and the make.
- `sample.heic`: `heif-enc -q 30 photo.jpg` of a 320x240 `testsrc` JPEG (needs `libheif-plugin-x265`), then `exiftool -DateTimeOriginal="2024-06-01 10:20:30" -Make=TestCam sample.heic`.
- `portrait.heic`: `heif-enc -q 30` of `portrait.jpg`; heif-enc turns its EXIF Orientation 6 into a HEIF rotation, so it is stored 160x120 and shows as 120x160. `heif-convert` applies that rotation (and writes Orientation 1), so `Generate` passes no orientation to ffmpeg for HEIC.
- `rated.jpg`: a copy of `photo.jpg` with Lightroom-style embedded XMP: `exiftool -XMP-xmp:Rating=4 -XMP-xmp:Label=Blue rated.jpg`.
