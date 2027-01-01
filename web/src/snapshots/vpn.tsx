import { RoomContext } from '../components/room/RoomContext'
import { VpnWindow } from '../components/room/VpnWindow'
import { fakeRoom, type Scene } from './scene'

const room = fakeRoom({
  vpn: { id: 2, state: 'up', choices: [
    { id: 1, name: 'jp-tyo-wg-001', country: 'JP' },
    { id: 2, name: 'se-sto-wg-001', country: 'SE' },
    { id: 3, name: 'United States', country: 'US' },
  ] },
  vpnPending: null,
  vpnError: '',
})

export const vpnScenes: Scene[] = [
  { name: 'vpn-window', about: 'The VPN a room goes through', width: 1000, surface: 'page', window: { height: 640 },
    render: () => <RoomContext.Provider value={room}><VpnWindow onClose={() => {}} /></RoomContext.Provider> },
]
