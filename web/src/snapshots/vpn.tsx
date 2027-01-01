import { RoomContext } from '../components/room/RoomContext'
import { VpnWindow } from '../components/room/VpnWindow'
import { fakeRoom, type Scene } from './scene'

const country = (code: string, servers: number, ping = 0, name = '') => ({ code, servers, cities: code === 'SE' ? ['Gothenburg', 'Malmö', 'Stockholm'] : [], name, ping, speed: 0 })
const server = (name: string, city: string, ping: number, speed = 0) => ({ id: `4/${name}`, service: 'mullvad', name, country: 'SE', city, line: 20, ping, speed })

const room = fakeRoom({
  vpn: { choice: 'mullvad:SE', state: 'up', server: server('se-sto-wg-001', 'Stockholm', 9, 312e6), services: [
    { id: 'mullvad', servers: 524, unsorted: [], countries: [country('AL', 4), country('AU', 22), country('AT', 5), country('BE', 3), country('BR', 7), country('CA', 29), country('DE', 23, 27), country('JP', 9), country('SE', 31, 9), country('US', 199, 104)] },
    { id: 'proton', servers: 2, unsorted: [], countries: [country('JP', 1, 283, 'wg-JP-FREE-30'), country('US', 1, 153, 'wg-US-FREE-82')] }] },
  vpnPending: null,
  vpnError: '',
  vpnTesting: '',
  vpnServers: {},
  vpnCheck: { server: '4/se-sto-wg-001', packets: 200, lost: Array.from({ length: 40 }, (_, i) => i === 11 ? 1 : 0), ping: 9, done: true },
})

export const vpnScenes: Scene[] = [
  { name: 'vpn-window', about: 'The VPN a room goes through', width: 1000, surface: 'page', window: { height: 820 },
    render: () => <RoomContext.Provider value={room}><VpnWindow onClose={() => {}} /></RoomContext.Provider> },
]
