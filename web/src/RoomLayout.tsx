import {
  CarouselLayout,
  ConnectionStateToast,
  ControlBar,
  DisconnectButton,
  FocusLayoutContainer,
  GridLayout,
  LayoutContextProvider,
  RoomAudioRenderer,
  useCreateLayoutContext,
  usePinnedTracks,
  useTracks,
} from '@livekit/components-react'
import {
  isEqualTrackRef,
  isTrackReference,
  type TrackReferenceOrPlaceholder,
  type WidgetState,
} from '@livekit/components-core'
import { RoomEvent, Track } from 'livekit-client'
import { useEffect, useRef, useState } from 'react'
import { AfkButton, AfkOverlay, AfkProvider } from './Afk'
import { useAfk } from './afkContext'
import ChatPanel from './ChatPanel'
import RoomSidebar from './RoomSidebar'
import { hasVideo } from './stageTracks'
import VolumeTile, { FocusTile } from './VolumeTile'

/**
 * Sala: barra lateral com os participantes (volume de cada um), palco com a grade
 * de câmeras (a tela compartilhada ganha destaque, como no VideoConference do
 * LiveKit), controles e AFK. O chat de texto fica escondido até alguém clicar em
 * "Chat" (ver ChatPanel).
 */
export default function RoomLayout({ token }: { token: string }) {
  return (
    <AfkProvider>
      <Room token={token} />
    </AfkProvider>
  )
}

function Room({ token }: { token: string }) {
  const { afk } = useAfk()
  const tracks = useTracks(
    [
      { source: Track.Source.Camera, withPlaceholder: true },
      { source: Track.Source.ScreenShare, withPlaceholder: false },
    ],
    {
      // ligar/desligar a câmera também muda o que o palco mostra
      updateOnlyOn: [
        RoomEvent.ActiveSpeakersChanged,
        RoomEvent.TrackMuted,
        RoomEvent.TrackUnmuted,
        RoomEvent.TrackPublished,
        RoomEvent.TrackUnpublished,
        RoomEvent.TrackSubscribed,
        RoomEvent.TrackUnsubscribed,
      ],
      onlySubscribed: false,
    },
  )
  // o palco só mostra quem tem imagem; os demais ficam na lista ao lado
  const stageTracks = tracks.filter(hasVideo)
  const [widgetState, setWidgetState] = useState<WidgetState>({
    showChat: false,
    unreadMessages: 0,
    showSettings: false,
  })
  const layoutContext = useCreateLayoutContext()
  const screenShares = tracks
    .filter(isTrackReference)
    .filter((t) => t.publication.source === Track.Source.ScreenShare)
  const focusTrack = usePinnedTracks(layoutContext)?.[0]
  const carouselTracks = stageTracks.filter((t) => !isEqualTrackRef(t, focusTrack))
  const autoPinned = useRef<TrackReferenceOrPlaceholder | null>(null)

  useEffect(() => {
    const pin = layoutContext.pin.dispatch
    const subscribed = screenShares.some((t) => t.publication.isSubscribed)
    if (subscribed && autoPinned.current === null) {
      pin?.({ msg: 'set_pin', trackReference: screenShares[0] })
      autoPinned.current = screenShares[0]
    } else if (
      autoPinned.current &&
      !screenShares.some((t) => t.publication.trackSid === autoPinned.current?.publication?.trackSid)
    ) {
      pin?.({ msg: 'clear_pin' })
      autoPinned.current = null
    }
    if (focusTrack && !isTrackReference(focusTrack)) {
      const updated = tracks.find(
        (t) => t.participant.identity === focusTrack.participant.identity && t.source === focusTrack.source,
      )
      if (updated && updated !== focusTrack && isTrackReference(updated)) {
        pin?.({ msg: 'set_pin', trackReference: updated })
      }
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    screenShares.map((t) => `${t.publication.trackSid}_${t.publication.isSubscribed}`).join(),
    focusTrack?.publication?.trackSid,
    tracks,
  ])

  return (
    <div className="room-shell">
      <LayoutContextProvider value={layoutContext} onWidgetChange={setWidgetState}>
        <RoomSidebar />
        <div className="room-main">
          <div className="stage">
            {focusTrack ? (
              <div className="lk-focus-layout-wrapper">
                <FocusLayoutContainer>
                  <CarouselLayout tracks={carouselTracks}>
                    <VolumeTile />
                  </CarouselLayout>
                  <FocusTile trackRef={focusTrack} />
                </FocusLayoutContainer>
              </div>
            ) : stageTracks.length > 0 ? (
              <div className="lk-grid-layout-wrapper">
                <GridLayout tracks={stageTracks}>
                  <VolumeTile />
                </GridLayout>
              </div>
            ) : (
              <div className="stage-empty">
                <p>Ninguém com a câmera ou a tela ligada</p>
                <span>Quem ligar a câmera ou compartilhar a tela aparece aqui. A lista ao lado mostra todo mundo na sala.</span>
              </div>
            )}
            <AfkOverlay />
          </div>
          <div className="controls">
            <div className="controls__media" inert={afk}>
              <ControlBar controls={{ microphone: true, camera: true, screenShare: true, chat: true, leave: false, settings: false }} />
            </div>
            <div className="controls__end">
              <AfkButton />
              <DisconnectButton className="leave-btn">Sair</DisconnectButton>
            </div>
          </div>
        </div>
        <ChatPanel token={token} open={widgetState.showChat} />
      </LayoutContextProvider>
      <RoomAudioRenderer muted={afk} />
      <ConnectionStateToast />
    </div>
  )
}
