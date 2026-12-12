import Checkbox from './checkbox';
import type { Config } from './config';
import DataSources from './data-source';
import FilePath from './file-path';
import FolderPath from './folder-path';
import Image from './image';
import MultipleOptions from './multiple-options';
import Number from './number';
import Options from './options';
import Seed from './seed';
import Text from './text';

const types: Record<string, Config> = {
	Checkbox,
	Text,
	Number,
	Options,
	Seed,
	MultipleOptions,
	DataSources,
	FilePath,
	FolderPath,
	Image,
};

export default types;
