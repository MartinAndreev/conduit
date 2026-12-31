import createGif from '@media/v0-12-0/create.gif';
import createStill from '@media/v0-12-0/create.webp';
import iconGif from '@media/v0-12-0/icon.gif';
import iconStill from '@media/v0-12-0/icon.webp';
import renameGif from '@media/v0-12-0/rename.gif';
import renameStill from '@media/v0-12-0/rename.webp';
import type { News } from '../model/news';

export const v0_12_0: News = {
  version: '0.12.0',
  items: [
    {
      gif: iconGif,
      still: iconStill,
      en: {
        title: 'Conduit stays at hand',
        text: 'Closing the window now only hides it, and your agents keep working. The icon in the menu bar or beside the clock opens it again, checks for updates and quits.',
        alt: 'The window closes, and Open Conduit in the menu of the icon brings it back.',
      },
      bg: {
        title: 'Conduit остава под ръка',
        text: 'Затварянето на прозореца вече само го скрива и агентите продължават да работят. Иконата в лентата с менюта или до часовника го отваря пак, проверява за нова версия и спира Conduit.',
        alt: 'Прозорецът се затваря, а „Отвори Conduit“ в менюто на иконата го връща.',
      },
    },
    {
      gif: renameGif,
      still: renameStill,
      keys: 'F2',
      en: {
        title: 'Rename files in place',
        text: 'Type the new name right in the file list. Open tabs follow the file or folder.',
        alt: 'The file shipping.go gets the name delivery.go right in the file list.',
      },
      bg: {
        title: 'Преименуване на място',
        text: 'Напишете новото име направо в списъка с файлове. Отворените раздели следват файла или папката.',
        alt: 'Файлът shipping.go получава името delivery.go направо в списъка с файлове.',
      },
    },
    {
      gif: createGif,
      still: createStill,
      en: {
        title: 'New files and folders in place',
        text: 'The name goes right where the file will be. A name like docs/api makes both folders.',
        alt: 'The new file README.md appears in the folder checkout, and then the folder docs/api.',
      },
      bg: {
        title: 'Нови файлове и папки на място',
        text: 'Името се пише точно там, където ще бъде файлът. Име като docs/api създава и двете папки.',
        alt: 'Новият файл README.md се появява в папката checkout, а после и папката docs/api.',
      },
    },
  ],
};
