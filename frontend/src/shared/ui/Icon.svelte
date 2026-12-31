<script lang="ts">
  import add from '@/assets/icons/add.svg?raw'
  import alert from '@/assets/icons/alert.svg?raw'
  import arrowUp from '@/assets/icons/arrow-up.svg?raw'
  import attachment from '@/assets/icons/attachment.svg?raw'
  import calendar from '@/assets/icons/calendar.svg?raw'
  import check from '@/assets/icons/check.svg?raw'
  import checkmark from '@/assets/icons/checkmark.svg?raw'
  import chevronDown from '@/assets/icons/chevron-down.svg?raw'
  import chevronRight from '@/assets/icons/chevron-right.svg?raw'
  import circle from '@/assets/icons/circle.svg?raw'
  import crown from '@/assets/icons/crown.svg?raw'
  import star from '@/assets/icons/star.svg?raw'
  import clockAlert from '@/assets/icons/clock-alert.svg?raw'
  import close from '@/assets/icons/close.svg?raw'
  import sample from '@/assets/icons/sample.svg?raw'
  import copy from '@/assets/icons/copy.svg?raw'
  import deleteIcon from '@/assets/icons/delete.svg?raw'
  import document from '@/assets/icons/document.svg?raw'
  import download from '@/assets/icons/download.svg?raw'
  import edit from '@/assets/icons/edit.svg?raw'
  import eye from '@/assets/icons/eye.svg?raw'
  import eyeOff from '@/assets/icons/eye-off.svg?raw'
  import fileDownload from '@/assets/icons/file-download.svg?raw'
  import filter from '@/assets/icons/filter.svg?raw'
  import flag from '@/assets/icons/flag.svg?raw'
  import flowchart from '@/assets/icons/flowchart.svg?raw'
  import folder from '@/assets/icons/folder.svg?raw'
  import gitBranch from '@/assets/icons/git-branch.svg?raw'
  import grid from '@/assets/icons/grid.svg?raw'
  import help from '@/assets/icons/help.svg?raw'
  import key from '@/assets/icons/key.svg?raw'
  import link from '@/assets/icons/link.svg?raw'
  import tag from '@/assets/icons/tag.svg?raw'
  import lock from '@/assets/icons/lock.svg?raw'
  import layers from '@/assets/icons/layers.svg?raw'
  import list from '@/assets/icons/list.svg?raw'
  import map from '@/assets/icons/map.svg?raw'
  import mic from '@/assets/icons/mic.svg?raw'
  import more from '@/assets/icons/more.svg?raw'
  import pan from '@/assets/icons/pan.svg?raw'
  import pause from '@/assets/icons/pause.svg?raw'
  import pin from '@/assets/icons/pin.svg?raw'
  import play from '@/assets/icons/play.svg?raw'
  import toStart from '@/assets/icons/to-start.svg?raw'
  import pinFilled from '@/assets/icons/pin-filled.svg?raw'
  import pinOff from '@/assets/icons/pin-off.svg?raw'
  import redo from '@/assets/icons/redo.svg?raw'
  import renew from '@/assets/icons/renew.svg?raw'
  import repeat from '@/assets/icons/repeat.svg?raw'
  import save from '@/assets/icons/save.svg?raw'
  import search from '@/assets/icons/search.svg?raw'
  import scroll from '@/assets/icons/scroll.svg?raw'
  import settings from '@/assets/icons/settings.svg?raw'
  import arrange from '@/assets/icons/arrange.svg?raw'
  import clearIcon from '@/assets/icons/clear.svg?raw'
  import fit from '@/assets/icons/fit.svg?raw'
  import fullscreen from '@/assets/icons/fullscreen.svg?raw'
  import fullscreenExit from '@/assets/icons/fullscreen-exit.svg?raw'
  import imageOpen from '@/assets/icons/image-open.svg?raw'
  import select from '@/assets/icons/select.svg?raw'
  import sidebar from '@/assets/icons/sidebar.svg?raw'
  import subtract from '@/assets/icons/subtract.svg?raw'
  import target from '@/assets/icons/target.svg?raw'
  import terminal from '@/assets/icons/terminal.svg?raw'
  import undo from '@/assets/icons/undo.svg?raw'

  const ICONS: Record<string, string> = {
    add,
    alert,
    arrange,
    'arrow-up': arrowUp,
    attachment,
    calendar,
    check,
    checkmark,
    'chevron-down': chevronDown,
    'chevron-right': chevronRight,
    circle,
    crown,
    star,
    clear: clearIcon,
    'clock-alert': clockAlert,
    close,
    copy,
    sample,
    delete: deleteIcon,
    document,
    download,
    edit,
    eye,
    'eye-off': eyeOff,
    'file-download': fileDownload,
    fit,
    fullscreen,
    'fullscreen-exit': fullscreenExit,
    'image-open': imageOpen,
    filter,
    search,
    flag,
    flowchart,
    folder,
    'git-branch': gitBranch,
    grid,
    help,
    key,
    tag,
    lock,
    layers,
    link,
    list,
    map,
    mic,
    more,
    pan,
    pause,
    pin,
    play,
    'to-start': toStart,
    'pin-filled': pinFilled,
    'pin-off': pinOff,
    redo,
    renew,
    repeat,
    save,
    scroll,
    select,
    settings,
    sidebar,
    subtract,
    target,
    terminal,
    undo,
  }

  let { name, size = 16, label = '' }: { name: string, size?: number, label?: string } = $props()

  let svg = $derived(ICONS[name] ?? '')
</script>

<span
  class="icon"
  style:--icon-size="{size}px"
  aria-hidden={label ? undefined : 'true'}
  aria-label={label || undefined}
  role={label ? 'img' : undefined}
>
  {@html svg}
</span>

<style>
  .icon {
    display: inline-flex;
    flex-shrink: 0;
    width: var(--icon-size, 16px);
    height: var(--icon-size, 16px);
    color: inherit;
  }

  .icon :global(svg) {
    width: 100%;
    height: 100%;
    display: block;
  }
</style>
