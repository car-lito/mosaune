// Explicit local launch of an isolated acceptance instance; never runs as part
// of build or CI. It never opens data/ (the everyday catalogue): each instance
// lives in its own folder under build/recette/, ignored by Git, on its own port.
import {readFileSync,existsSync,mkdirSync} from 'node:fs';
import {fileURLToPath} from 'node:url';
import {dirname,resolve,relative,sep} from 'node:path';
import {spawn} from 'node:child_process';
const root=resolve(dirname(fileURLToPath(import.meta.url)),'..');
const usage='Usage : node scripts/run-recette.mjs <nom> [--port 47900]\n<nom> : lettres, chiffres et tirets. Le même nom reprend la même instance (redémarrage).';
const args=process.argv.slice(2);
const name=args[0];
let port='47900';
if(args.length===3&&args[1]==='--port'&&/^\d{4,5}$/.test(args[2]))port=args[2];
else if(args.length!==1)throw Error(usage);
if(!/^[a-z0-9][a-z0-9-]{0,40}$/.test(name??''))throw Error(usage);
const base=resolve(root,'build','recette');
const dataDir=resolve(base,name);
if(!dataDir.startsWith(base+sep))throw Error(usage);
const {version}=JSON.parse(readFileSync(resolve(root,'package.json'),'utf8'));
const platform=process.platform==='win32'?'windows':process.platform;
const arch=process.arch==='x64'?'amd64':process.arch;
const binary=resolve(root,`build/mosaune-${version}-${platform}-${arch}${platform==='windows'?'.exe':''}`);
if(!existsSync(binary))throw Error('Construisez d’abord avec node scripts/project.mjs build.');
const fresh=!existsSync(dataDir);
mkdirSync(dataDir,{recursive:true});
console.log(`${fresh?'Nouvelle instance':'Reprise de l’instance'} ${relative(root,dataDir)} : http://127.0.0.1:${port}`);
console.log('Catalogue vide et isolé. Arrêt : Ctrl+C. Supprimer le dossier pour repartir de zéro.');
const child=spawn(binary,['-data-dir',dataDir,'-listen','127.0.0.1','-port',port],{cwd:root,stdio:'inherit',windowsHide:true});
child.on('error',e=>{console.error(e.message);process.exitCode=1});
child.on('exit',code=>{process.exitCode=code??1});
