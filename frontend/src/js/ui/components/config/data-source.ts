import m from 'mithril';

import { buildId } from 'js/types/basic-info';
import { sources } from 'js/core/store';

import Select from 'js/ui/shoelace/select';

import Config from 'js/ui/components/config/config';

export default {
	name: 'Data Source',
	default: () => ({
		selected: '',
	}),
	view: () => ({
		view: ({ attrs }) => {
			const value = attrs.value as {
				selected: string;
			};

			return m(Select, {
				selected: value.selected,
				keys: sources.value.map((s) => buildId('source', s)),
				names: sources.value.map((s) => `${s.name} (${s.author})`),
				onInput: (e) => attrs.onChange({ ...value, selected: e.value }),
			});
		},
	}),
} as Config;
