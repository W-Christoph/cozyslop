// What the browser counts about the stream it receives, all since the media
// connection started.
export interface StreamStats {
  time: number // ms
  udp: boolean | null // null: the browser does not say
  // Of the sound's packets. They tell how much the network loses: they are
  // never sent again, while the picture's are, and then count as received.
  received: number
  lost: number
  samples: number // of sound, played
  concealed: number // of those, made up because the packet was lost or late
  resent: number // requests to send packets of the picture again
  frozen: number // seconds the picture stood still, counted once it moves again
  frames: number // of the picture, decoded
}

const count = (value: unknown) => typeof value === 'number' && Number.isFinite(value) ? value : 0

export function readStreamStats(report: { values(): Iterable<any> }): StreamStats | null {
  const all = [...report.values()]
  const byId = new Map(all.map((entry) => [entry.id, entry]))
  const inbound = (kind: string) => all.find((entry) => entry.type === 'inbound-rtp' && entry.kind === kind)
  const audio = inbound('audio'), video = inbound('video')
  if (!audio) return null
  // Chrome and Safari name the pair in use on the transport, Firefox marks it.
  const pair = byId.get(all.find((entry) => entry.type === 'transport' && entry.selectedCandidatePairId)?.selectedCandidatePairId)
    ?? all.find((entry) => entry.type === 'candidate-pair' && entry.selected)
  const protocol = byId.get(pair?.localCandidateId)?.protocol
  return {
    time: audio.timestamp,
    udp: typeof protocol === 'string' ? protocol.toLowerCase() === 'udp' : null,
    received: count(audio.packetsReceived),
    lost: count(audio.packetsLost),
    samples: count(audio.totalSamplesReceived),
    concealed: count(audio.concealedSamples),
    resent: count(video?.nackCount),
    frozen: count(video?.totalFreezesDuration),
    frames: count(video?.framesDecoded),
  }
}
