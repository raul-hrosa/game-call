# Volume por participante (design curto)

Aprovado pelo dono do projeto em 2026-12-19 (conversa).

## Intenção
Cada pessoa na sala ajusta, só para si, o volume dos outros (e da tela compartilhada de cada um), sem afetar ninguém mais.

## Escopo
- Ícone de alto-falante em cada card de participante remoto, visível ao passar o mouse ou ao focar por teclado; sempre visível em telas sem hover e quando a pessoa está silenciada/abaixada.
- Clicar abre um popover com controle deslizante 0–100% e botão "Silenciar para mim".
- Card de tela compartilhada controla o áudio da tela (`ScreenShareAudio`); os demais controlam o microfone.
- Volume e mudo guardados no `localStorage`, por nome da pessoa e origem (mic/tela).
- Não há amplificação acima de 100% (decisão do dono: 0–100% está ótimo).
- Seu próprio card não tem o controle.

## Abordagem
Substituir o `VideoConference` pronto por um layout próprio montado com as peças exportadas do LiveKit (grade, foco na tela compartilhada, carrossel, barra de controles, áudio). Cada card é o `ParticipantTile` padrão dentro de um invólucro que adiciona o controle de volume. Sem chat (fora de escopo da Etapa A).

## Fora de escopo
Volume acima de 100%, sincronizar volumes entre dispositivos, controle de volume na lista lateral (Etapa B).
