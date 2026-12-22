import { LiveKitRoom } from '@livekit/components-react'
import type { JoinChoices } from './JoinPage'
import { reportError } from './errorReporting'
import RoomLayout from './RoomLayout'
import RoomSounds from './RoomSounds'
import { SessionReporter } from './useSessionReporter'

type Props = {
  token: string
  serverUrl: string
  choices: JoinChoices
  onDisconnected: () => void
}

export default function RoomPage({ token, serverUrl, choices, onDisconnected }: Props) {
  return (
    <LiveKitRoom
      className="room"
      data-lk-theme="default"
      token={token}
      serverUrl={serverUrl}
      connect
      audio={choices.audioEnabled}
      video={choices.videoEnabled}
      options={{
        audioCaptureDefaults: { deviceId: choices.audioDeviceId || undefined },
        videoCaptureDefaults: { deviceId: choices.videoDeviceId || undefined },
      }}
      onDisconnected={onDisconnected}
      onError={(e) => {
        console.error('LiveKit:', e)
        reportError(e)
      }}
    >
      <SessionReporter token={token} />
      <RoomSounds />
      <RoomLayout token={token} />
    </LiveKitRoom>
  )
}
