/// Select ExoPlayer only for Android TV when the native player has not
/// been replaced by a test/custom player. Phones and desktop keep their
/// existing playback engines.
bool shouldUseExoPlayerForAndroidPlayback({
  required bool android,
  required bool television,
  required bool exoConfigured,
  required bool customPlayer,
}) =>
    android && television && exoConfigured && !customPlayer;

bool shouldUseMpvEmbedForPlayback({
  required bool android,
  required bool television,
  required bool mpvEmbedConfigured,
  required bool softwareDecoderSelected,
  required bool customPlayer,
  bool beelinkGtKingPro = false,
}) =>
    android &&
    (television || beelinkGtKingPro) &&
    mpvEmbedConfigured &&
    !softwareDecoderSelected &&
    !customPlayer;

/// The blurred backdrop is composited at 1/[portraitBlurDownscaleFactor]
/// resolution and scaled back up. A full-screen Gaussian blur at 4K UI
/// resolution (3840x2160, sigma 26, every frame) saturates weak TV GPUs
/// and causes periodic stutter; the backdrop is blurred anyway, so the
/// downscale is visually indistinguishable while cutting blur cost by
/// roughly the square of the factor.
const double portraitBlurDownscaleFactor = 4;

/// Blur sigma in full-resolution space. Divide by
/// [portraitBlurDownscaleFactor] when applying it to the downscaled layer
/// so the visual blur strength stays the same.
const double portraitBlurSigma = 26;

bool shouldUsePortraitBlurBackground({
  required bool enabled,
  required bool textureRendererAvailable,
  required bool loading,
  required bool hasError,
  required double aspectRatio,
}) =>
    enabled &&
    textureRendererAvailable &&
    !loading &&
    !hasError &&
    aspectRatio.isFinite &&
    aspectRatio > 0 &&
    aspectRatio < 1;

/// Windows uses the regular MPV texture renderer; Android needs the MPV
/// backend because ExoPlayer does not expose the texture path used for blur.
bool supportsPortraitBlurBackground({
  required bool android,
  required bool windows,
  required bool androidMpvConfigured,
}) =>
    windows || (android && androidMpvConfigured);
