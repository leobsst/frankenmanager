# Screens of the store, the same on iOS (capture.sh) and Android (capture-android.sh), sourced by both.
# screen <NN> <lang>: sets LINK (demo link, after frankenmanager://), NAME and WAIT (seconds until it is drawn). The
# taps match the labels of the language. The hero image (00, hero.mjs) comes first, made of the overview (02) in light
# and the containers (03) in dark.
SCREENS="01 02 03 04 05"

screen() {
  local add
  if [ "$2" = en ]; then add='Add%20a%20project'; else add='Ajouter%20un%20projet'; fi
  case $1 in
    01) LINK="demo/instances?x=1"; NAME=instances; WAIT=6 ;;
    02) LINK="demo/?x=1"; NAME=overview; WAIT=6 ;;
    03) LINK="demo/conteneurs?x=1"; NAME=containers; WAIT=6 ;;
    04) LINK="demo/projets?tap=$add"; NAME=add_project; WAIT=8 ;;
    05) LINK="demo/parametres?x=1"; NAME=settings; WAIT=6 ;;
    *) echo "Unknown screen $1" >&2; return 1 ;;
  esac
}
