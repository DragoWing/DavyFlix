/**
 * DavyFlix fork: the built-in profile avatars. Same ids and names as
 * `internal/profileavatar/davyflix_presets.go`; the pictures are drawn by
 * `web/scripts/generate-davyflix-avatars.mjs`. A profile without a chosen or
 * uploaded avatar gets one of these from the server.
 */
export const DAVYFLIX_AVATAR_STYLE = "davyflix";

/** The styles a picker offers. A profile that uses another upstream style keeps it. */
export const OFFERED_AVATAR_STYLES = [DAVYFLIX_AVATAR_STYLE, "bottts-neutral", "fun-emoji"];

const AVATARS: [name: string, en: string, nl: string][] = [
  ["vampire", "Vampire", "Vampier"],
  ["zombie", "Zombie", "Zombie"],
  ["mummy", "Mummy", "Mummie"],
  ["werewolf", "Werewolf", "Weerwolf"],
  ["witch", "Witch", "Heks"],
  ["clown", "Clown", "Clown"],
  ["detective", "Detective", "Detective"],
  ["agent", "Secret agent", "Geheim agent"],
  ["gangster", "Gangster", "Gangster"],
  ["bandit", "Bank robber", "Bankrover"],
  ["chemist", "Chemist", "Scheikundige"],
  ["doctor", "Surgeon", "Chirurg"],
  ["knight", "Knight", "Ridder"],
  ["queen", "Queen", "Koningin"],
  ["dragon", "Dragon", "Draak"],
  ["viking", "Viking", "Viking"],
  ["samurai", "Samurai", "Samoerai"],
  ["elf", "Elf", "Elf"],
  ["spacepilot", "Space pilot", "Ruimtepiloot"],
  ["cyborg", "Cyborg", "Cyborg"],
  ["explorer", "Adventurer", "Avonturier"],
  ["cowboy", "Cowboy", "Cowboy"],
  ["racer", "Racing driver", "Coureur"],
  ["mermaid", "Mermaid", "Zeemeermin"],
  ["fox", "Fox", "Vos"],
  ["cat", "Cat", "Kat"],
  ["bear", "Bear", "Beer"],
  ["dog", "Dog", "Hond"],
  ["bunny", "Bunny", "Konijn"],
  ["owl", "Owl", "Uil"],
  ["frog", "Frog", "Kikker"],
  ["penguin", "Penguin", "Pinguïn"],
  ["panda", "Panda", "Panda"],
  ["lion", "Lion", "Leeuw"],
  ["koala", "Koala", "Koala"],
  ["dino", "Dino", "Dino"],
  ["popcorn", "Popcorn", "Popcorn"],
  ["clapper", "Clapperboard", "Filmklapper"],
  ["robot", "Robot", "Robot"],
  ["ghost", "Ghost", "Spook"],
  ["alien", "Alien", "Alien"],
  ["astronaut", "Astronaut", "Astronaut"],
  ["ninja", "Ninja", "Ninja"],
  ["pirate", "Pirate", "Piraat"],
  ["wizard", "Wizard", "Tovenaar"],
  ["monster", "Monster", "Monster"],
  ["hero", "Superhero", "Superheld"],
  ["unicorn", "Unicorn", "Eenhoorn"],
];

export function davyFlixAvatars(language: string) {
  const dutch = language.toLowerCase().startsWith("nl");
  return AVATARS.map(([name, en, nl]) => {
    const id = `farm-davyflix-${name}`;
    return {
      id,
      label: dutch ? nl : en,
      previewUrl: `/profile-avatars/${id}.png`,
      styleId: DAVYFLIX_AVATAR_STYLE,
    };
  });
}
