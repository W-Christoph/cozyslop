// What the room says about a person, the same wherever they are shown.

import type { User } from './protocol'

// The picture of someone who has none.
export const DEFAULT_AVATAR = '/png/default_avatar.png'
export const avatarOf = (user: { avatarUrl: string; anonymous?: boolean }) =>
  user.avatarUrl || (user.anonymous ? '/png/default_avatar_on_alpha.png' : DEFAULT_AVATAR)

// Why someone does not see and hear the stream; '' if they do.
export function soundState(user: Pick<User, 'muted' | 'paused' | 'listening'>) {
  if (user.muted) return user.paused ? 'Stream paused' : 'Sound off'
  return user.listening ? 'Listening, no picture' : ''
}

// A nickname as mentions write it.
export function pingName(nickname: string): string {
  return nickname.replace(/\s/g, '').toLowerCase()
}

export function matchedPingNames(users: ReadonlyMap<string, User>): ReadonlySet<string> {
  return new Set([...users.values()].map((user) => pingName(user.nickname)))
}
