package history

// GraphRow is one commit's row of the commit graph. Lanes are columns,
// counted from 0 on the left; a row is drawn from its top edge to its bottom
// edge, so the lines of neighbouring rows meet.
type GraphRow struct {
	Lane int `json:"lane"` // the column of the commit's dot
	// Lines are segments [fromLane, fromY, toLane, toY], where y is 0 at
	// the top of the row, 1 at the dot's height and 2 at the bottom.
	Lines [][4]int `json:"lines"`
	Width int      `json:"width"` // columns in use in this row
}

// layout places commits, listed so that every commit comes before its
// parents, on lanes: each lane waits for the next commit of one line of
// history. A commit takes the leftmost lane waiting for it; lanes that waited
// for it too end there. Its first parent continues its lane, unless another
// lane already waits for that parent; each other parent joins the lane that
// waits for it or opens the leftmost free one. Freed lanes are reused, so
// lines never cross a lane that is still in use.
func layout(commits []Entry) []GraphRow {
	rows := make([]GraphRow, len(commits))
	var lanes []string // the commit each lane waits for; "" is free
	free := func(skip int) int {
		for i, h := range lanes {
			if h == "" && i != skip {
				return i
			}
		}
		lanes = append(lanes, "")
		return len(lanes) - 1
	}
	waiting := func(hash string) int {
		for i, h := range lanes {
			if h == hash {
				return i
			}
		}
		return -1
	}
	for i, c := range commits {
		row := GraphRow{Lines: [][4]int{}}
		lane := waiting(c.Hash)
		if lane < 0 {
			lane = free(-1) // a branch tip: nothing above leads here
		}
		row.Lane = lane
		// Above the dot: lanes that end here, and lanes that pass by.
		for k, h := range lanes {
			switch h {
			case "":
			case c.Hash:
				row.Lines = append(row.Lines, [4]int{k, 0, lane, 1})
				lanes[k] = ""
			default:
				row.Lines = append(row.Lines, [4]int{k, 0, k, 2})
			}
		}
		// Below the dot: one line per parent.
		for n, p := range c.Parents {
			to := waiting(p)
			if to < 0 {
				if n == 0 {
					to = lane
				} else {
					to = free(lane)
				}
				lanes[to] = p
			}
			row.Lines = append(row.Lines, [4]int{lane, 1, to, 2})
		}
		for len(lanes) > 0 && lanes[len(lanes)-1] == "" {
			lanes = lanes[:len(lanes)-1]
		}
		row.Width = max(lane+1, len(lanes))
		for _, l := range row.Lines {
			row.Width = max(row.Width, l[0]+1, l[2]+1)
		}
		rows[i] = row
	}
	return rows
}
