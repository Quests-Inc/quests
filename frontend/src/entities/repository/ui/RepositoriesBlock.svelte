<script lang="ts">
 import {listRepositories,createRepository,linkRepository,unlinkRepository,updateRepository,type Repository,type RepositoryLink,type RepositoryView} from '@/shared/api/repositories.ts'
 import {ago} from '@/shared/lib/time.ts'
 import ContextMenu from '@/shared/ui/ContextMenu.svelte'
 import {copyText} from '@/shared/lib/clipboard.ts'
 import SidebarLayout from '@/shared/ui/SidebarLayout.svelte'
 import SidebarTools from '@/shared/ui/SidebarTools.svelte'
 import Icon from '@/shared/ui/Icon.svelte'
 import EmptyState from '@/shared/ui/EmptyState.svelte'
 import {sidebars,SIDEBAR_ONE_PANE} from '@/shared/lib/sidebar.svelte.ts'
 import {replaceSearch} from '@/shared/lib/urlSearch.ts'
 import {untrack,onMount} from 'svelte'
 import RepositoryTokenHelp from './RepositoryTokenHelp.svelte'
 import RepositoryBrowser from './RepositoryBrowser.svelte'
 import RepositoryPipelines from './RepositoryPipelines.svelte'
 import ModalShell from '@/shared/ui/ModalShell.svelte'
 import ModalHead from '@/shared/ui/ModalHead.svelte'
 import ModalFoot from '@/shared/ui/ModalFoot.svelte'
 let {owner}:{owner?:RepositoryLink}=$props()
 let repos=$state<Repository[]>([]),error=$state(''),busy=$state(false),loaded=$state(false),expanded=$state(false),creating=$state(false),selected=$state<number|null>(untrack(()=>{const raw=new URL(location.href).searchParams.get('repo')||'';const id=Number(raw.split('/')[0]);return Number.isFinite(id)&&id>0?id:null}))
 let search=$state(''),attaching=$state(false),editingId=$state<number|null>(null),slug=$state(''),originalSlug=$state('')
 let title=$state(''),kind=$state('local'),url=$state(''),branch=$state('main'),token=$state(''),attachId=$state(''),quota=$state(0),tokenSaved=$state(false),removeToken=$state(false)
 let refreshNo=$state(0)
 let detailTab=$state<'code'|'pipelines'>('code')
 let helpOpen=$state(false)
 const localHelpPrefix=$derived.by(()=>{
  const sample=repos.find(r=>r.kind==='local'&&r.url)
  const raw=sample?.url?.startsWith('/')?`${location.origin}${sample.url}`:sample?.url||`${location.origin}/git/workspace-1/`
  const base=raw.slice(0,raw.lastIndexOf('/')+1)
  return `git config --global url."${base}".insteadOf "q:"`
 })
 type RepoPreview={title:string;author:string;date:string;branch:string}
 const PREVIEWS_KEY='quests.repo.previews.v1'
 function loadPreviews():Record<number,RepoPreview>{try{const raw=JSON.parse(localStorage.getItem(PREVIEWS_KEY)??'{}');return raw&&typeof raw==='object'&&!Array.isArray(raw)?raw:{}}catch{return{}}}
 let previews=$state<Record<number,RepoPreview>>(loadPreviews())
 function recordPreview(id:number,view:RepositoryView){const c=view.commits?.[0];if(!c)return;previews={...previews,[id]:{title:c.title,author:c.author,date:c.date,branch:view.branch||''}};try{localStorage.setItem(PREVIEWS_KEY,JSON.stringify(previews))}catch{/* ignore */}}
 const SOURCE:{[k:string]:{label:string;color:string}}={local:{label:'свой git',color:'#3a9a7a'},github:{label:'github',color:'#6a7ab8'},gitlab:{label:'gitlab',color:'#c47a20'}}
 /** Путь, с которым открыли репозиторий (ссылка вида repo=5/путь); сбрасывается первым переходом внутри дерева. */
 let deepPath=$state(untrack(()=>{const p=new URL(location.href).searchParams.get('path');return p&&p.startsWith('/')?p.slice(1):p||''}))
 const shown=$derived(owner?repos.filter(repo=>repo.links.some(l=>l.kind===owner.kind&&l.id===owner.id)):repos.filter(repo=>{const q=search.trim().toLowerCase().replace(/^(?:repository|repo)=/,'');return !q||String(repo.id)===q||repo.slug?.includes(q)||repo.title.toLowerCase().includes(q)||repo.url.toLowerCase().includes(q)}))
 $effect(()=>{if(!owner){const id=selected;untrack(()=>replaceSearch(id?{repo:id,...(deepPath?{path:deepPath}:{})}:{tab:'repositories'}))}})
 const available=$derived(repos.filter(repo=>!shown.some(x=>x.id===repo.id)))
 $effect(()=>{void owner?.id;void owner?.kind;void refreshNo;const abort={active:true};loaded=false
 void listRepositories().then(result=>{if(abort.active){repos=result.items??[];quota=result.quota_bytes??0;loaded=true}}).catch(e=>{if(abort.active)error=e.message||String(e)});return()=>{abort.active=false}})
 async function create(event:SubmitEvent){event.preventDefault();busy=true;error='';try{if(editingId!==null){await updateRepository(editingId,{title,slug,branch,...(kind!=='local'?{url,...(removeToken?{token:''}:token.trim()?{token:token.trim()}:{})}:{})})}else{await createRepository({title,slug,kind,url,branch,token,owner})};creating=false;title='';token='';expanded=true;refreshNo++}catch(e){error=e.message||String(e)}finally{busy=false}}
 async function attach(){if(!owner||!attachId)return;busy=true;error='';try{await linkRepository(Number(attachId),owner);refreshNo++;attachId='';attaching=false;expanded=true}catch(e){error=e.message||String(e)}finally{busy=false}}
 async function detach(repo:Repository){if(!owner)return;busy=true;try{await unlinkRepository(repo.id,owner);refreshNo++}catch(e){error=e.message||String(e)}finally{busy=false}}

 function openCreate(){tokenSaved=false;removeToken=false;editingId=null;title='';slug='';kind='local';url='';branch='main';creating=true;token='';error=''}
 function openEdit(repo:Repository){tokenSaved=repo.has_token;removeToken=false;editingId=repo.id;title=repo.title;slug=repo.slug??'';originalSlug=slug;kind=repo.kind;url=repo.url;branch=repo.branch;token='';error='';creating=true}
 function selectRepo(id:number,path?:string){selected=id;deepPath=path??'';if(window.matchMedia(SIDEBAR_ONE_PANE).matches)sidebars.setCollapsed('repositories',true);replaceSearch(path?{repo:id,path}:{repo:id})}
 let menu=$state<{repo:Repository;x:number;y:number}|null>(null)
 function context(event:MouseEvent,repo:Repository){event.preventDefault();menu={repo,x:event.clientX,y:event.clientY}}
 async function menuAction(action:string){const repo=menu?.repo;if(!repo)return;try{if(action==='edit')openEdit(repo);else if(action==='ref')await copyText(`repo=${repo.id}`);else if(action==='link')await copyText(new URL(`?repo=${repo.id}`,location.href).href);else if(action==='source'){const source=repo.clone_url||repo.url;if(!source)throw new Error('Адрес репозитория недоступен');await copyText(new URL(source,location.origin).href)}}catch(e){error=e.message||String(e)}}
 onMount(()=>{const open=(e:Event)=>{const d=(e as CustomEvent<{id:number;path?:string}>).detail;if(!owner)selectRepo(d.id,d.path)};window.addEventListener('quests:repository',open);return()=>window.removeEventListener('quests:repository',open)})
 const activeRepo=$derived(repos.find(repo=>repo.id===selected)??null)
</script>
{#if owner}
 <section class="repositories repositories--linked" aria-label="Привязанные репозитории">
  {#if shown.length}<button type="button" class="block__label repo-heading" aria-expanded={expanded} onclick={()=>expanded=!expanded}>Репозитории ({shown.length}) <Icon name={expanded?'chevron-down':'chevron-right'} size={12}/></button>{:else}<span class="block__label repo-heading">Репозитории</span>{/if}
  {#if error}<p role="alert" class="repo-error">{error}</p>{/if}
  {#if expanded && shown.length}<ul class="repo-links">{#each shown as repo (repo.id)}<li class="repo-link">
   <a href={`?repo=${repo.id}`}><Icon name="folder" size={16}/><span>{repo.title}</span></a><small>{repo.kind==='local'?'Свой Git':repo.kind} · {repo.branch}</small>
   <button type="button" class="repo-unlink" disabled={busy} onclick={()=>detach(repo)} title="Отвязать репозиторий" aria-label={`Отвязать ${repo.title}`}><Icon name="close" size={14}/></button>
  </li>{/each}</ul>{/if}
  <div class="repo-attach-line"><button type="button" class="repo-text-action" aria-expanded={attaching} onclick={()=>attaching=!attaching}>Привязать репозиторий</button><span> или </span><button type="button" class="repo-text-action" onclick={openCreate}>создать новый</button></div>
  {#if attaching}<div class="repo-attach"><select aria-label="Привязать существующий репозиторий" bind:value={attachId}><option value="">Существующий репозиторий…</option>{#each available as repo}<option value={repo.id}>{repo.title}</option>{/each}</select><button type="button" class="btn btn--ghost" disabled={busy||!attachId} onclick={attach}>Привязать</button>{#if !available.length}<span class="hint">Нет непривязанных репозиториев.</span>{/if}</div>{/if}
 </section>
{:else}
 <SidebarLayout key="repositories" hasSelection={Boolean(activeRepo)}>
  {#snippet sidebar()}<aside class="repo-sidebar" aria-label="Репозитории пространства">
   <SidebarTools bind:value={search} label="Поиск репозиториев" placeholder="Название, адрес или ID" createLabel="Новый репозиторий" onCreate={openCreate}>
    <div class="repo-summary"><span>{shown.length} из {repos.length}</span><span>Git: {Math.round(repos.reduce((sum,r)=>sum+r.bytes,0)/1048576)} / {Math.round(quota/1048576)} МБ</span></div>
   </SidebarTools>
   <div class="repo-list">{#if error}<p role="alert" class="repo-empty repo-error">{error}</p>{:else if !loaded}<p class="repo-empty hint" role="status">Загрузка репозиториев…</p>{:else if !shown.length}{#if search.trim()}<EmptyState variant="inline" title="Ничего не найдено" />{:else}<EmptyState variant="inline" title="Репозиториев пока нет" />{/if}{/if}
    {#each shown as repo (repo.id)}{@const last=previews[repo.id]}<button type="button" class="repo-row" class:repo-row--on={selected===repo.id} aria-current={selected===repo.id?'true':undefined} onclick={()=>selectRepo(repo.id)} oncontextmenu={e=>context(e,repo)}>
     <span class="repo-row__title">{repo.title}</span>
     <span class="repo-row__chips"><span class="repo-chip" style:--tag={SOURCE[repo.kind]?.color}>{SOURCE[repo.kind]?.label??repo.kind}</span>{#if repo.branch&&repo.branch!=='main'&&repo.branch!=='master'}<span class="repo-chip" title="Ветка по умолчанию">{repo.branch}</span>{/if}</span>
     {#if last}<span class="repo-row__meta"><span class="repo-row__commit" title={`${last.author} · ${last.title}`}>{last.title}</span><span class="repo-row__time">{ago(last.date)}</span></span>{/if}
    </button>{/each}
   </div>
   <div class="repo-sidebar__foot">
    <button type="button" class="repo-help-btn" onclick={()=>helpOpen=true}>
     <Icon name="help" size={15}/>
     <span>Справка по Git</span>
    </button>
   </div>
  </aside>{/snippet}
  <section class="repo-detail" aria-label="Репозиторий">
   {#if activeRepo}<header class="repo-detail__head"><h1 oncontextmenu={e=>context(e,activeRepo)}>{activeRepo.title}</h1><div class="repo-detail__tabs" role="tablist" aria-label="Раздел репозитория"><button type="button" role="tab" aria-selected={detailTab==='code'} class:repo-tab--on={detailTab==='code'} onclick={()=>detailTab='code'}>Код</button><button type="button" role="tab" aria-selected={detailTab==='pipelines'} class:repo-tab--on={detailTab==='pipelines'} onclick={()=>detailTab='pipelines'}>Пайплайны</button></div><button type="button" class="repo-settings" title="Редактировать репозиторий" aria-label="Редактировать репозиторий" onclick={()=>openEdit(activeRepo)}><Icon name="edit" size={18}/></button></header><div class="repo-detail__body">{#if detailTab==='pipelines'}<RepositoryPipelines repoId={activeRepo.id}/>{:else}{#key activeRepo}<RepositoryBrowser repo={activeRepo} initialPath={deepPath} onNavigate={()=>deepPath=''} onLoaded={v=>recordPreview(activeRepo.id,v)}/>{/key}{/if}</div>{:else}<EmptyState variant="panel" title="Репозитории" hint="Выберите репозиторий для просмотра дерева." />{/if}
  </section>
 </SidebarLayout>
{/if}
<ModalShell open={helpOpen} onClose={()=>helpOpen=false} labelledby="repo-help-title" maxWidth="38rem">
 <ModalHead id="repo-help-title" title="Справка по Git в Quests" onClose={()=>helpOpen=false}/>
 <div class="repo-help">
  <section class="repo-help__card">
   <h3>Доступ и права</h3>
   <p class="hint">Для локальных Git-репозиториев используется логин аккаунта Quests и его API-токен для этого пространства (Настройки → Подключения). Для <code>push</code> нужны права владельца.</p>
  </section>
  <section class="repo-help__card">
   <h3>Короткие адреса <code>q:</code></h3>
   <p class="hint">Один раз выполните на своём компьютере для этого пространства:</p>
   <div class="repo-help__cmd">
    <code>{localHelpPrefix}</code>
    <button type="button" class="repo-help__copy" title="Копировать" aria-label="Копировать настройку q:" onclick={()=>copyText(localHelpPrefix)}><Icon name="copy" size={15}/></button>
   </div>
   <p class="hint">После этого можно клонировать как <code>git clone q:&lt;slug&gt;.git</code>.</p>
  </section>
  <section class="repo-help__card">
   <h3>Не вводить токен каждый раз</h3>
   <p class="hint">Разовая настройка git на вашей машине — токен запомнится после первого push:</p>
   <div class="repo-help__cmd">
    <code>git config --global credential.helper store</code>
    <button type="button" class="repo-help__copy" title="Копировать" aria-label="Копировать credential.helper" onclick={()=>copyText('git config --global credential.helper store')}><Icon name="copy" size={15}/></button>
   </div>
   <p class="hint">Токен ляжет в <code>~/.git-credentials</code> открытым текстом (только на своей машине). Если работаете с несколькими пространствами, добавьте <code>git config --global credential.useHttpPath true</code>. Ненадолго и без записи на диск — <code>git config --global credential.helper 'cache --timeout 14400'</code>.</p>
  </section>
 </div>
</ModalShell>
<ContextMenu open={Boolean(menu)} x={menu?.x??0} y={menu?.y??0} items={[{id:'ref',label:`Копировать repo=${menu?.repo.id??''}`,icon:'copy'},{id:'edit',label:'Изменить',icon:'edit'},{id:'source',label:'Копировать источник',icon:'terminal'},{id:'link',label:'Копировать ссылку',icon:'attachment'}]} onSelect={menuAction} onClose={()=>menu=null}/>
<ModalShell open={creating} onClose={()=>{if(!busy)creating=false}} closeDisabled={busy} labelledby="repo-create-title" maxWidth="38rem"><ModalHead id="repo-create-title" title={editingId===null?"Новый репозиторий":"Настройки репозитория"} onClose={()=>creating=false} closeDisabled={busy}/><form class="modal__form" onsubmit={create}>
 <label class="field"><span class="label">Название</span><input required bind:value={title} maxlength="200"/></label>
 <label class="field"><span class="label">Slug репозитория</span><input aria-label="Slug репозитория" required={editingId!==null} pattern="[a-z0-9]+(-[a-z0-9]+)*" maxlength="63" placeholder="Автоматически: repo-ID" bind:value={slug}/></label>
 <p class="hint">Уникален внутри пространства. Строчные латинские буквы, цифры и дефисы. Изменение названия не меняет slug.</p>
 {#if editingId!==null && slug!==originalSlug}<p class="hint">Git-адрес изменится. Обновите origin в локальном клоне.</p>{/if}
 <label class="field"><span class="label">Хранение</span><select bind:value={kind} disabled={editingId!==null}><option value="local">Свой Git в Quests</option><option value="github">GitHub</option><option value="gitlab">GitLab</option></select></label>
 {#if kind!=='local'}<label class="field"><span class="label">Адрес репозитория</span><input type="url" required placeholder={`https://${kind}.com/owner/project`} bind:value={url}/></label><label class="field"><span class="label">{editingId===null?'Токен доступа · необязательно':tokenSaved?'Заменить токен доступа':'Токен доступа'}</span><input aria-label="Токен доступа" type="password" autocomplete="new-password" disabled={removeToken} placeholder={tokenSaved?'Сохранён · пусто — оставить текущий':'Не задан'} bind:value={token}/></label>
 {#if editingId!==null && tokenSaved}<label class="hint"><input type="checkbox" bind:checked={removeToken}/> Удалить сохранённый токен</label>{/if}
 <p class="hint">{tokenSaved?'Сохранённый токен не показывается. Пустое поле оставит его без изменений.':'Для публичного репозитория токен необязателен; для приватного нужен токен с доступом к нему.'} Токен хранится зашифрованным. Дерево и история доступны участникам пространства.</p>
 <RepositoryTokenHelp {kind}/>
 {/if}
 <label class="field"><span class="label">Ветка</span><input required bind:value={branch}/></label>
 {#if error}<p role="alert" class="repo-error">{error}</p>{/if}
 <ModalFoot onCancel={()=>creating=false} submitLabel={editingId===null?"Создать":"Сохранить"} {busy}/>
</form></ModalShell>
<style>
 .repo-settings{display:inline-flex;align-items:center;justify-content:center;flex:none;width:2.25rem;height:2.25rem;padding:0;border:0;border-radius:var(--radius-md);background:transparent;color:var(--color-fg-muted);cursor:pointer}.repo-settings:hover{color:var(--color-accent)}.repo-settings:focus-visible{outline:2px solid var(--color-accent);outline-offset:2px}

 .repositories--linked{display:grid;gap:.75rem;min-width:0;margin-bottom:1.5rem}
 .repo-heading{display:flex;align-items:center;gap:.3rem;width:fit-content;margin:0;padding:0;border:0;background:transparent;line-height:1}
 button.repo-heading{cursor:pointer}button.repo-heading:hover{color:var(--color-fg-muted)}
 .repo-links{display:grid;gap:.5rem;list-style:none;margin:0;padding:0}
 .repo-link{display:flex;align-items:center;gap:.5rem;padding:.5rem .75rem;border-radius:var(--pill-radius,12px);background:var(--pill-bg,#0f0f0f);box-shadow:var(--pill-shadow,none);min-width:0;flex-wrap:wrap}
 .repo-link a{display:flex;align-items:center;gap:.35rem;min-width:0;flex:1;font-weight:600}.repo-link a span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
 .repo-link small{color:var(--color-fg-muted);font-family:var(--font-ui);font-size:.75rem}
 .repo-unlink{display:flex;padding:.25rem;background:transparent;border:0;color:var(--color-fg-muted);cursor:pointer}
 .repo-text-action{padding:0;background:transparent;border:0;color:var(--color-accent);font:inherit;text-decoration:underline;text-underline-offset:.2em;cursor:pointer}
 .repo-attach-line{font-size:var(--text-sm, .875rem);font-weight:400;display:flex;align-items:baseline;gap:.35rem;flex-wrap:wrap;color:var(--color-fg-muted)}.repo-attach{display:flex;gap:.5rem;align-items:center;flex-wrap:wrap}.repo-attach select{min-width:0;max-width:100%;flex:1}
 .repo-sidebar{display:flex;flex-direction:column;min-height:0;overflow:hidden;font-family:var(--font-ui);background:var(--color-bg-raised,#141414)}
 .repo-summary{display:flex;justify-content:space-between;gap:.5rem;flex-wrap:wrap;font-size:.75rem;color:var(--color-fg-muted)}
 .repo-list{overflow:auto;min-height:0;flex:1;display:grid;align-content:start;gap:0;padding:.25rem 0}
 .repo-row{display:grid;gap:.22rem;width:100%;text-align:left;border:0;border-left:2px solid transparent;border-bottom:1px solid color-mix(in srgb,var(--color-border) 45%,transparent);background:transparent;color:var(--color-fg);padding:.5rem .7rem .5rem .6rem;cursor:pointer;font:inherit;min-width:0;transition:background .12s ease,border-color .12s ease}
 .repo-row:hover{background:color-mix(in srgb,var(--color-fg,#e8e8e8) 4%,transparent)}
 .repo-row--on,.repo-row--on:hover{border-left-color:var(--color-accent,#c9a227);background:color-mix(in srgb,var(--color-accent,#c9a227) 14%,var(--color-bg-raised,#1a1a1a))}
 .repo-row__title{font-family:var(--font-body,Georgia,serif);font-size:var(--text-sm,.875rem);font-weight:600;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.repo-row--on .repo-row__title{color:var(--color-accent)}
 .repo-row__chips{display:flex;gap:.35rem;flex-wrap:wrap;min-width:0}
 .repo-chip{display:inline-block;max-width:100%;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;padding:.05rem .45rem;border-radius:999px;font-size:.68rem;font-family:var(--font-ui);letter-spacing:.04em;color:color-mix(in srgb,var(--tag,#9a9a9a) 80%,var(--color-fg));background:color-mix(in srgb,var(--tag,#9a9a9a) 14%,transparent)}
 .repo-row__meta{display:flex;align-items:baseline;gap:.5rem;min-width:0;font-size:.75rem;color:var(--color-fg-muted)}
 .repo-row__commit{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.repo-row__time{flex:none;white-space:nowrap}
 .repo-detail{min-width:0;min-height:0;overflow:auto}.repo-detail__head{display:flex;justify-content:space-between;align-items:center;gap:.75rem;padding:1.5rem 2rem 1rem;border-bottom:1px solid var(--color-border)}.repo-detail h1{margin:0;font-size:1.5rem;overflow-wrap:anywhere;flex:1 1 auto}.repo-detail__tabs{display:inline-flex;gap:.25rem;padding:.2rem;border:1px solid var(--color-border);border-radius:10px;background:var(--color-bg-raised,#141414)}.repo-detail__tabs button{padding:.25rem .65rem;border:0;border-radius:7px;background:transparent;color:var(--color-fg-muted);font:inherit;font-size:.8rem;cursor:pointer}.repo-detail__tabs button.repo-tab--on{background:color-mix(in srgb,var(--color-accent) 18%,var(--color-bg));color:var(--color-accent);font-weight:600}.repo-detail__body{padding:1.5rem 2rem}.repo-empty{padding:1rem;margin:0}.repo-error{color:var(--color-danger)}
 .repo-sidebar__foot{flex:none;border-top:1px solid var(--color-border);padding:.45rem .6rem}
 .repo-help-btn{display:flex;align-items:center;justify-content:center;gap:.45rem;width:100%;padding:.45rem .55rem;border:0;border-radius:var(--radius-md,6px);background:transparent;color:var(--color-fg-muted);font:inherit;font-size:.82rem;line-height:1;cursor:pointer}
 .repo-help-btn :global(.icon){display:block;flex:none;transform:translateY(-0.5px)}
 .repo-help-btn:hover{color:var(--color-fg);background:color-mix(in srgb,var(--color-fg) 6%,transparent)}
 .repo-help{display:grid;gap:.75rem;padding:1rem 1.25rem 1.25rem;font-family:var(--font-ui)}
 .repo-help__card{display:grid;gap:.45rem;padding:.8rem .95rem;border:1px solid var(--color-border);border-radius:var(--radius-lg,10px);background:var(--color-bg,#121212)}
 .repo-help__card h3{margin:0;font-size:.9rem;color:var(--color-fg)}
 .repo-help__card .hint{margin:0;line-height:1.45}
 .repo-help__cmd{display:flex;align-items:center;gap:.5rem;padding:.35rem .45rem .35rem .65rem;border:1px solid var(--color-border);border-radius:var(--radius-md,6px);background:var(--color-bg-raised,#1a1a1a)}
 .repo-help__cmd code{flex:1;min-width:0;overflow-wrap:anywhere;font-size:.78rem;color:var(--color-fg)}
 .repo-help__copy{flex:none;display:inline-flex;align-items:center;justify-content:center;width:1.9rem;height:1.9rem;padding:0;border:0;border-radius:var(--radius-md,6px);background:transparent;color:var(--color-fg-muted);cursor:pointer}
 .repo-help__copy:hover{color:var(--color-accent)}
 @media(max-width:45rem){.repo-detail__head,.repo-detail__body{padding:1rem}}
</style>
