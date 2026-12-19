import {
  CarouselLayout,
  ConnectionStateToast,
  ControlBar,
  FocusLayout,
  FocusLayoutContainer,
  GridLayout,
  LayoutContextProvider,
  RoomAudioRenderer,
  useCreateLayoutContext,
  usePinnedTracks,
  useTracks,
} from '@livekit/components-react'
import { isEqualTrackRef, isTrackReference, type TrackReferenceOrPlaceholder } from '@livekit/components-core'
import { RoomEvent, Track } from 'livekit-client'
import { useEffect, useRef } from 'react'
import VolumeTile, { VolumeBadge } from './VolumeTile'

/**
 * Mesmo comportamento do VideoConference do LiveKit (grade; a tela compartilhada
 * ganha destaque), mas com o controle de volume em cada card e sem chat.
 */
export default function RoomLayout() {
  const tracks = useTracks(
    [
      { source: Track.Source.Camera, withPlaceholder: true },
      { source: Track.Source.ScreenShare, withPlaceholder: false },
    ],
    { updateOnlyOn: [RoomEvent.ActiveSpeakersChanged], onlySubscribed: false },
  )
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
      <LayoutContextProvider value={layoutContext}>
        <div className="lk-video-conference-inner">
          {focusTrack ? (
            <div className="lk-focus-layout-wrapper">
              <FocusLayoutContainer>
                <CarouselLayout tracks={carouselTracks}>
                  <VolumeTile />
                </CarouselLayout>
                <div className="tile-wrap tile-wrap--focus">
                  <FocusLayout trackRef={focusTrack} />
                  <VolumeBadge trackRef={focusTrack} />
                </div>
              </FocusLayoutContainer>
            </div>
          ) : (
            <div className="lk-grid-layout-wrapper">
              <GridLayout tracks={tracks}>
                <VolumeTile />
              </GridLayout>
            </div>
          )}
          <ControlBar controls={{ chat: false, settings: false }} />
        </div>
      </LayoutContextProvider>
      <RoomAudioRenderer />
      <ConnectionStateToast />
    </div>
  )
}
