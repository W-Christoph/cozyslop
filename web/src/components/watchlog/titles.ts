import { preferences } from '../../app/state'

interface Titles { title: string; titleEnglish?: string }

// A show's title as chosen in the settings: the English one where there is
// one, or the original (romaji).
export function titleOf(anime: Titles) {
  return (preferences.value.englishTitles && anime.titleEnglish) || anime.title
}

// Its other title; "" if it has none.
export function otherTitle(anime: Titles) {
  const other = titleOf(anime) === anime.title ? anime.titleEnglish ?? '' : anime.title
  return other.toLowerCase() === titleOf(anime).toLowerCase() ? '' : other
}
