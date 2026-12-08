package subsync

// DavyFlix: AI subtitles take their timing from the file itself (a translated
// embedded track, or a transcript of the audio), so an automatic sync cannot
// improve them. Skipping it also spares the player a remount of the subtitle
// while it is on screen. The names match providerTranslated and
// providerTranscribed in internal/subtitles/ai.
func isAIGeneratedSubtitle(provider string) bool {
	return provider == "translated" || provider == "transcribed"
}
