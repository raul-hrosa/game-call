import {
  CarouselLayout,
  ConnectionStateToast,
  ControlBar,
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
import ChatPanel from './ChatPanel'
import VolumeTile, { FocusTile } from './VolumeTile'

/**
 * Mesmo comportamento do VideoConference do LiveKit (grade; a tela compartilhada
 * ganha destaque), mas com o controle de volume em cada card. O chat de texto
 * fica escondido até alguém clicar em "Chat" (ver ChatPanel).
 */
export default function RoomLayout({ token }: { token: string }) {
  const tracks = useTracks(
    [
      { source: Track.Source.Camera, withPlaceholder: true },
      { source: Track.Source.ScreenShare, withPlaceholder: false },
    ],
    { updateOnlyOn: [RoomEvent.ActiveSpeakersChanged], onlySubscribed: false },
  )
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
  const carouselTracks = tracks.filter((t) => !isEqualTrackRef(t, focusTrack))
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
    <div className="lk-video-conference">
      <LayoutContextProvider value={layoutContext} onWidgetChange={setWidgetState}>
        <div className="lk-video-conference-inner">
          {focusTrack ? (
            <div className="lk-focus-layout-wrapper">
              <FocusLayoutContainer>
                <CarouselLayout tracks={carouselTracks}>
                  <VolumeTile />
                </CarouselLayout>
                <FocusTile trackRef={focusTrack} />
              </FocusLayoutContainer>
            </div>
          ) : (
            <div className="lk-grid-layout-wrapper">
              <GridLayout tracks={tracks}>
                <VolumeTile />
              </GridLayout>
            </div>
          )}
          <ControlBar controls={{ chat: true, settings: false }} />
        </div>
        <ChatPanel token={token} open={widgetState.showChat} />
      </LayoutContextProvider>
      <RoomAudioRenderer />
      <ConnectionStateToast />
    </div>
  )
}
