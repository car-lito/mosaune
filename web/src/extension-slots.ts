// Presentation of an exclusive component slot, served by the host with the
// package list (server/extension_slots.go). Display-only: never sent back.
export type Slot={name:string;family:string;tag:string;summary:string;offer:string;details:string[];access:string;selectLabel:string;selectedLabel:string;removeWarning:string;notices?:Record<string,string>;refresh?:string;unused?:string};

const generic:Record<string,string>={install:'Module installé. Activez-le puis choisissez-le.',enable:'Module activé. Son choix est indiqué sur sa fiche.',disable:'Module désactivé. Votre catalogue est conservé.',select:'Ce module sera utilisé désormais. Les analyses non enregistrées de ce média ont été interrompues.',restore:'Version précédente restaurée. Votre choix et votre collection sont conservés.',remove:'Module désinstallé. Votre catalogue est conservé. Choisissez un autre module pour le remplacer.'};

// A slot the host did not describe is shown as such, never as another slot.
export const unknownSlot:Slot={name:'Module',family:'Module',tag:'Module',summary:'Description indisponible pour ce type de module.',offer:'Description indisponible pour ce type de module.',details:['Description indisponible pour ce type de module. Mettez à jour Mosaune.'],access:'Accès non décrit par ce serveur.',selectLabel:'Utiliser ce module',selectedLabel:'Utilisé',removeWarning:''};

export function slotFor(presentations:Record<string,Slot>|undefined,kind:string):Slot{
 return presentations&&Object.hasOwn(presentations,kind)?presentations[kind]:unknownSlot;
}
export function slotStatus(p:{enabled:boolean;selected:boolean},slot:Slot,safeMode:boolean):string{
 return safeMode?'Suspendu':!p.enabled?'Désactivé':p.selected?slot.selectedLabel:'Actif · non sélectionné';
}
export function slotNotice(slot:Slot,operation:string):string{
 return slot.notices?.[operation]??slot.notices?.default??generic[operation]??'';
}
// Only known views can be notified; an unknown name notifies nothing.
const events:Record<string,string>={detail:'mosaune:detail-changed',catalogue:'mosaune:catalogue-changed',extensions:'mosaune:extensions-changed'};
export function slotEvent(slot:Slot):string{return slot.refresh&&Object.hasOwn(events,slot.refresh)?events[slot.refresh]:'';}
