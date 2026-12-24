<script lang="ts">
 import {browseRepository,browseRepositoryEntries,fetchRepositoryReadme,type Repository,type RepositoryReadme,type RepositoryView} from '@/shared/api/repositories.ts'
 import {untrack} from 'svelte'
 import {ago} from '@/shared/lib/time.ts'
 import FileKindIcon from '@/shared/ui/FileKindIcon.svelte'
 import Icon from '@/shared/ui/Icon.svelte'
 import MarkdownBody from '@/shared/ui/MarkdownBody.svelte'
 import Picker from '@/shared/ui/Picker.svelte'
 import EmptyState from '@/shared/ui/EmptyState.svelte'
 import {copyText} from '@/shared/lib/clipboard.ts'
 let {repo,initialPath='',onNavigate,onLoaded}:{repo:Repository,initialPath?:string,onNavigate?:()=>void,onLoaded?:(view:RepositoryView)=>void}=$props()
 let branch=$state(''),commit=$state(''),path=$state(''),data=$state<RepositoryView|null>(null),error=$state(''),loading=$state(false),timesLoading=$state(false),revision=$state(0),force=$state(false),key=$state(''),hit=$state(''),hitFresh=$state('auto'),readme=$state<RepositoryReadme|null>(null),readmeLoading=$state(false),readmeError=$state('')
 $effect(()=>{const next=`${repo.id}:${repo.url}:${repo.branch}`;if(key!==next){key=next;branch=repo.branch;commit='';path=initialPath||'';data=null;hit=initialPath||'';hitFresh='auto'}})
 // Подсветка живёт до первого самостоятельного перехода пользователя внутри дерева.
 $effect(()=>{if(hitFresh==='auto'){hitFresh=path;return}if(hit&&path!==hit){hit='';onNavigate?.()}})
 // Повторная ссылка на файл того же репозитория (дерево уже открыто) ведёт путь заново.
 $effect(()=>{if(initialPath&&initialPath!==path&&key===`${repo.id}:${repo.url}:${repo.branch}`){path=initialPath;hit=initialPath;hitFresh='auto';data=null;commit=''}})
 $effect(()=>{const id=repo.id,b=branch,p=path,c=commit;void revision;const refresh=untrack(()=>force);untrack(()=>{force=false});if(!b)return;const abort=new AbortController();loading=true;error=''
 void browseRepository(id,b,p,abort.signal,c,refresh).then(result=>{
  if(abort.signal.aborted)return
  data=result
  readme=null
  readmeError=''
  if(p===''&&c==='')onLoaded?.(result)
  if(result.readme_path) loadReadme(id,b,result.readme_path,c,abort.signal)
  // Файлы и коммиты уже на экране; времена последнего коммита по записям — самое медленное
  // (вызов провайдеру на каждую запись), поэтому едут вторым запросом после рендера.
  if(repo.kind!=='local'&&!result.empty) loadTimes(id,b,p,c,refresh,abort.signal)
  if(p&&hit===p) queueMicrotask(()=>{const el=document.querySelector(`[data-entry="${CSS.escape(p)}"]`);el?.scrollIntoView({block:'center'})})
 }).catch(e=>{if(!abort.signal.aborted)error=e.message||String(e)}).finally(()=>{if(!abort.signal.aborted)loading=false});return()=>abort.abort()})
 function loadReadme(id:number,b:string,rPath:string,c:string,sig:AbortSignal){
  readmeLoading=true
  readmeError=''
  void fetchRepositoryReadme(id,b,rPath,c,sig).then(res=>{
   if(!sig.aborted) readme=res
  }).catch(e=>{
   if(!sig.aborted) readmeError=(e as Error).message||String(e)
  }).finally(()=>{
   if(!sig.aborted) readmeLoading=false
  })
 }
 function loadTimes(id:number,b:string,p:string,c:string,refresh:boolean,sig:AbortSignal){
  timesLoading=true
  void browseRepositoryEntries(id,b,p,c,refresh).then(res=>{
   if(sig.aborted||!data)return
   const times=new Map(res.tree.map(e=>[e.path,e.last_commit]))
   data={...data,tree:data.tree.map(e=>{const last=times.get(e.path);return last?{...e,last_commit:last}:e})}
  }).catch(()=>{}).finally(()=>{if(!sig.aborted)timesLoading=false})
 }
 const entries=$derived([...(data?.tree??[])].sort((a,b)=>Number(b.kind==='directory')-Number(a.kind==='directory')||a.name.localeCompare(b.name)))
 const clone=$derived(data?.clone_url?.startsWith('/')?`${location.origin}${data.clone_url}`:data?.clone_url||repo.url)
 const branchOptions=$derived.by(()=>{
  const list=(data?.branches??[]).map(name=>({id:name,label:name}))
  const cur=branch||repo.branch||'main'
  if(!list.some(o=>o.id===cur))return [{id:cur,label:cur},...list]
  return list
 })
 const commitOptions=$derived([
  {id:'',label:'Последний в ветке'},
  ...(data?.commits??[]).map(item=>({id:item.id,label:`${item.id.slice(0,8)} · ${item.title}`})),
 ])
</script>
<div class="repo-browser">
 {#if clone}<div class="repo-clone"><code>{clone}</code><button type="button" class="repo-action" title="Копировать адрес" aria-label="Копировать адрес" onclick={()=>copyText(clone)}><Icon name="copy" size={17}/></button></div>{/if}
 <div class="repo-tools">
  <div class="repo-field">
   <span class="repo-field__label">Ветка</span>
   <Picker
    options={branchOptions}
    value={branch}
    allowNone={false}
    showDot={false}
    searchable={branchOptions.length > 8}
    label="Ветка репозитория"
    disabled={loading}
    onChange={id=>{branch=id;commit='';path=''}}
   />
  </div>
  <div class="repo-field repo-field--grow">
   <span class="repo-field__label">Коммит</span>
   <Picker
    options={commitOptions}
    value={commit}
    allowNone={false}
    showDot={false}
    searchable={commitOptions.length > 8}
    label="Коммит репозитория"
    disabled={loading}
    onChange={id=>{commit=id;path=''}}
   />
  </div>
  <button type="button" class="repo-action" title="Обновить" aria-label="Обновить" onclick={()=>{force=true;revision++}} disabled={loading}><Icon name="renew" size={17}/></button>
 </div>
 {#if loading}<p role="status" class="hint">Загрузка дерева…</p>{:else if error}<p class="repo-error" role="alert">{error}</p>{:else if data}
  {#if data.limited}<p class="hint">Часть списка или истории недоступна.</p>{/if}
  {#if data.empty}<EmptyState variant="panel" title="Пустой репозиторий" hint="Отправьте первый коммит из локального клона." />{:else}
   <nav aria-label="Путь в репозитории"><button type="button" onclick={()=>path=''}>Корень</button>{#if path}<span> / {path}</span><button type="button" onclick={()=>path=path.split('/').slice(0,-1).join('/')}>↑ Выше</button>{/if}<code>{data.selected_commit?.slice(0,8)}</code></nav>
   <ul class="repo-tree">{#each entries as entry (entry.path)}<li data-entry={entry.path} class:repo-tree--hit={entry.path===hit}>
    <span class="repo-entry">{#if entry.kind==='directory'}<button type="button" onclick={()=>path=entry.path}><Icon name="folder" size={17}/><span>{entry.name}/</span></button>{:else}<span class="repo-file"><FileKindIcon att={{filename:entry.name}} size={17}/><span>{entry.name}{entry.kind==='symlink'?' ↗':''}</span></span>{/if}</span>
    <span class="repo-message" title={entry.last_commit?.title??(timesLoading?'Уточняю историю…':'История недоступна')}>{entry.last_commit?.title??(timesLoading?'…':'—')}</span>
    {#if entry.last_commit}<time datetime={entry.last_commit.date} title={`${entry.last_commit.author} · ${new Date(entry.last_commit.date).toLocaleString()}`}>{ago(entry.last_commit.date)}</time>{:else}<span class="repo-date">{timesLoading?'…':'—'}</span>{/if}
   </li>{/each}</ul>
   {#if data.readme_name}
    <section class="repo-readme" aria-label={data.readme_name}>
     <header class="repo-readme__head">
      <Icon name="document" size={15}/>
      <span>{data.readme_name}</span>
     </header>
     <div class="repo-readme__body">
      {#if readmeLoading}
       <p class="hint" role="status">Загрузка {data.readme_name}…</p>
      {:else if readmeError}
       <p class="repo-error" role="alert">{readmeError}</p>
      {:else if readme}
       <MarkdownBody source={readme.content} />
       {#if readme.truncated}
        <p class="hint">Файл обрезан (показаны первые 256 КБ).</p>
       {/if}
      {/if}
     </div>
    </section>
   {/if}
  {/if}
 {/if}
</div>
<style>
 .repo-action{display:inline-flex;align-items:center;justify-content:center;flex:0 0 2.1rem;width:2.1rem;height:2.1rem;padding:0;border:0;border-radius:var(--radius-md);background:transparent;color:var(--color-fg-muted);cursor:pointer}
 .repo-action:hover{color:var(--color-accent);background:color-mix(in srgb,var(--color-fg) 6%,transparent)}
 .repo-action:disabled{opacity:.45;cursor:default}
 .repo-action:focus-visible{outline:2px solid var(--color-accent);outline-offset:2px}

 .repo-browser{font-family:var(--font-ui);display:grid;gap:.75rem;min-width:0;font-size:.875rem}

 .repo-clone{display:flex;align-items:center;gap:.5rem;padding:.35rem .4rem .35rem .75rem;border:1px solid var(--color-border);border-radius:var(--radius-lg,10px);background:var(--color-bg-raised,#1a1a1a)}
 .repo-clone code{overflow-wrap:anywhere;flex:1;min-width:0;font-size:.8rem;color:var(--color-fg)}

 .repo-tools{display:flex;gap:.75rem;align-items:end;flex-wrap:wrap;padding-top:.15rem}
 .repo-field{flex:0 1 12rem;min-width:0;display:grid;gap:.35rem}
 .repo-field--grow{flex:1 1 16rem;min-width:min(12rem,100%)}
 .repo-field__label{font-size:.75rem;color:var(--color-fg-muted)}

 .repo-tree li.repo-tree--hit{background:color-mix(in srgb,var(--color-accent) 9%,transparent);box-shadow:inset 2px 0 0 var(--color-accent)}
 .repo-tree li.repo-tree--hit .repo-file span,.repo-tree li.repo-tree--hit button span{color:var(--color-accent);font-weight:600}
 .repo-tree{display:grid;grid-template-columns:minmax(8rem,1fr) minmax(0,1.5fr) auto;column-gap:1rem;padding:0;list-style:none;margin:0;border-top:1px solid var(--color-border)}
 .repo-tree li{display:grid;grid-column:1 / -1;grid-template-columns:subgrid;align-items:center;column-gap:1rem;padding:.45rem .4rem;border-bottom:1px solid var(--color-border)}
 .repo-tree button,nav button{padding:0;background:transparent;border:0;color:var(--color-accent);font:inherit;cursor:pointer}
 .repo-entry{min-width:0}
 .repo-entry button,.repo-file{display:flex;align-items:center;gap:.5rem;min-width:0}
 .repo-entry span span,.repo-entry button span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
 .repo-file{color:var(--color-fg)}
 .repo-message{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;color:var(--color-fg-muted)}
 time,.repo-date{font-size:.75rem;color:var(--color-fg-muted);white-space:nowrap}
 @media(max-width:640px){.repo-tree{grid-template-columns:minmax(0,1fr) auto;column-gap:.4rem}.repo-tree li{row-gap:.4rem;column-gap:.4rem}.repo-message{grid-column:1;grid-row:2;font-size:.75rem}.repo-tree time,.repo-date{grid-column:2;grid-row:1 / span 2}}
 nav{display:flex;align-items:center;gap:.6rem;flex-wrap:wrap}
 nav code{margin-left:auto;color:var(--color-fg-muted);font-size:.75rem}
 .repo-readme{margin-top:1.5rem;border:1px solid var(--color-border-strong,#4a4a4a);border-radius:var(--radius-lg,10px);background:var(--color-bg-raised,#1a1a1a);box-shadow:0 2px 10px color-mix(in srgb,#000 22%,transparent);overflow:hidden}
 .repo-readme__head{display:flex;align-items:center;gap:.5rem;padding:.6rem 1.1rem;border-bottom:1px solid var(--color-border-strong,#4a4a4a);background:color-mix(in srgb,var(--color-fg,#e8e8e8) 5%,transparent);font-family:var(--font-mono,monospace);font-size:.8rem;font-weight:600;color:var(--color-fg)}
 .repo-readme__body{padding:1.25rem 1.5rem;min-width:0;overflow-wrap:anywhere}
 .repo-error{color:var(--color-danger)}
</style>
