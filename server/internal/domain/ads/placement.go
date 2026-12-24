package ads

import "strconv"

// Входнаяточка для запроса. На плейсменте может
// быть настроена медиаця или он может использоваться
// как ендпоинт для RTB
type Placement struct {
	ID uint

	// Site — название сайта, которому принадлежит плейсмент.
	// Заполняется только для аналитики (join с sites в repos/placements).
	Site string

	Active bool
}

// IDString возвращает id плейсмента строкой для событий аналитики.
// Нулевой id (плейсмент не определён) отдаёт пустую строку.
func (p Placement) IDString() string {
	if p.ID == 0 {
		return ""
	}

	return strconv.FormatUint(uint64(p.ID), 10)
}
