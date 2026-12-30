// Explore's streaming service picker: the person's services and the choice kept for later.
import { defaultRegion } from '#lib/ui/region.ts';
import { pickerServices, readServices, serviceRegion, writeServices, SERVICES_KEY, SERVICES_SHOWN, type WatchService } from './explore-services.ts';
import { api } from '#lib/core/api.ts';

export function createExploreServices(ctx: any) {
	const region = serviceRegion(defaultRegion());
	let services = $state<WatchService[]>([]);
	let listState = $state<'loading' | 'ready' | 'failed'>('loading');
	/** null until the person picks once (the row then asks them to). */
	let picked = $state<number[] | null>(null);
	const shownServices = $derived(pickerServices(services, picked ?? []));
	/** The ids the row is filled from: the picked ones, else the region's top few. */
	const usedServices = $derived(picked ?? shownServices.slice(0, SERVICES_SHOWN).map((s) => s.id));

	function readPicked() {
		try {
			picked = readServices(region, localStorage.getItem(SERVICES_KEY));
		} catch {
			/* Nothing saved. */
		}
	}

	/** Keeps the services this person has, on this device. */
	function savePicked(ids: number[]) {
		picked = ids;
		try {
			localStorage.setItem(SERVICES_KEY, writeServices(region, ids, localStorage.getItem(SERVICES_KEY)));
		} catch {
			/* Kept until the page closes. */
		}
	}

	async function loadServices() {
		listState = 'loading';
		try {
			services = (await api.get<{ services: WatchService[] }>(`/watch-services?region=${region}`, ctx.gone.signal)).services ?? [];
			listState = 'ready';
		} catch {
			services = [];
			listState = 'failed';
		}
	}

	// Leaving Explore stops the TMDB-backed asks still on their way.

	return {
		get picked() {
			return picked;
		},
		set picked(v) {
			picked = v;
		},
		get region() {
			return region;
		},
		readPicked,
		savePicked,
		get state() {
			return listState;
		},
		loadServices,
		get services() {
			return services;
		},
		set services(v) {
			services = v;
		},
		get usedServices() {
			return usedServices;
		},
	};
}
